package game

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/crypto/frpgcipher"
	"github.com/sstreight/dso/internal/frpg/rudp"
	"github.com/sstreight/dso/internal/proto/ds2pb"
	"github.com/sstreight/dso/internal/server/authtoken"
	"github.com/sstreight/dso/internal/server/store"
)

// These tests pin the identity-bound session logger contract: one record from
// the handler path and one from the teardown path must each carry player_id,
// psn_id and the connection context exactly once. The capture handler is
// the text handler, which prints every key-value pair it is given — a key
// bound by the logger and re-added manually shows up twice, so counting
// occurrences in the captured line is the proof of no duplication.

func logRecordLines(out, msg string) []string {
	var recs []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, `msg="`+msg+`"`) {
			recs = append(recs, line)
		}
	}
	return recs
}

func countLogKey(line, key string) int {
	// The text handler space-separates every pair, so the leading space
	// distinguishes player_id from host_player_id-style suffixes.
	return strings.Count(line, " "+key+"=")
}

func requireSingleRecord(t *testing.T, out, msg string) string {
	t.Helper()
	recs := logRecordLines(out, msg)
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 %q record, got %d", msg, len(recs))
	}
	return recs[0]
}

// TestHandlerRecordsBindIdentityOnce drives a real session over UDP: it logs
// in with the captured PS3 payload, then pings. Both the login line (bound
// inside handleWaitForUserLogin) and the ping line (bound by drain's
// per-message dispatch logger) must carry the identity exactly once, and no
// character_id — none is set at that point.
func TestHandlerRecordsBindIdentityOnce(t *testing.T) {
	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	cfg := config.Default()
	tok, key, addr := newCapturedTestService(t, cfg, log)

	loginRaw, err := hex.DecodeString(capturedWaitForUserLogin)
	if err != nil {
		t.Fatal(err)
	}

	conn, cipher, sess := dialEstablished(t, tok, key, addr)
	mc := rudp.NewMessageConn(sess)

	waitForReply(t, conn, cipher, sess, mc, opRequestWaitForUserLogin, loginRaw)
	waitForReply(t, conn, cipher, sess, mc, opServerPing, nil)

	out := logs.String()

	login := requireSingleRecord(t, out, "player logged in to game service")
	for _, k := range []string{"service", "peer", "token", "player_id", "psn_id"} {
		if n := countLogKey(login, k); n != 1 {
			t.Errorf("login record: %s appears %d times, want 1: %s", k, n, login)
		}
	}
	if !strings.Contains(login, "psn_id=comradesean") {
		t.Errorf("login record: psn_id value wrong: %s", login)
	}
	if n := countLogKey(login, "account_id"); n != 0 {
		t.Errorf("login record: account_id appears %d times, want 0 (the key is psn_id): %s", n, login)
	}
	if n := countLogKey(login, "character_id"); n != 0 {
		t.Errorf("login record: character_id appears %d times, want 0: %s", n, login)
	}

	ping := requireSingleRecord(t, out, "server ping")
	for _, k := range []string{"service", "peer", "token", "player_id", "psn_id"} {
		if n := countLogKey(ping, k); n != 1 {
			t.Errorf("ping record: %s appears %d times, want 1: %s", k, n, ping)
		}
	}
}

// TestTeardownRecordsBindIdentityOnce drops an idle session through
// pumpOnce — the teardown path — and checks the idle line and the sign
// cleanup line that follows it. Both carry the connection context from the
// session logger and the identity from boundLog, each exactly once.
func TestTeardownRecordsBindIdentityOnce(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	svc := New(config.Default(), log, authtoken.NewRegistry(), st)

	pid, err := st.PlayerID(context.Background(), "comradesean")
	if err != nil {
		t.Fatal(err)
	}
	if pid == 0 {
		t.Fatal("store did not allocate a player id")
	}

	// Mimic production lineage: cs.log carries the connection context the way
	// session() builds it, so boundLog layers identity on top of it.
	sess := rudp.NewServerSession(func(_ []byte, _ bool) error { return nil })
	cs := &clientSession{
		accountID: "comradesean",
		playerID:  pid,
		log:       log.With("service", "game", "peer", "127.0.0.1:50000", "token", "abcd"),
		lastSeen:  time.Now().Add(-sessionIdle - time.Minute),
		done:      make(chan struct{}),
		sess:      sess,
		conn:      rudp.NewMessageConn(sess),
	}
	svc.sessions["127.0.0.1:50000"] = cs
	createSign(t, svc, log, cs, 100, 7)

	svc.pumpOnce()

	out := logs.String()
	idle := requireSingleRecord(t, out, "game session idle, dropping")
	for _, k := range []string{"service", "peer", "token", "player_id", "psn_id"} {
		if n := countLogKey(idle, k); n != 1 {
			t.Errorf("idle record: %s appears %d times, want 1: %s", k, n, idle)
		}
	}

	removal := requireSingleRecord(t, out, "removing sign for departed host")
	for _, k := range []string{"service", "peer", "token", "player_id", "psn_id", "sign_id"} {
		if n := countLogKey(removal, k); n != 1 {
			t.Errorf("removal record: %s appears %d times, want 1: %s", k, n, removal)
		}
	}
}

// TestBoundCharacterIdAndTargetKeyCoexist pins the pairing the restored
// request-derived keys depend on: through the session's bound logger — the
// same way dispatch binds handlers post-login — one record from a restored
// site must carry the session's own slot as character_id and the slot the
// request names as target_character_id, each exactly once and with distinct
// values. The power stone registration line is the representative: the
// session plays slot 5, the request registers slot 2.
func TestBoundCharacterIdAndTargetKeyCoexist(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	svc := New(config.Default(), log, authtoken.NewRegistry(), st)

	pid, err := st.PlayerID(context.Background(), "comradesean")
	if err != nil {
		t.Fatal(err)
	}
	if pid == 0 {
		t.Fatal("store did not allocate a player id")
	}

	cs := &clientSession{
		accountID:   "comradesean",
		playerID:    pid,
		characterID: 5,
		log:         log.With("service", "game", "peer", "127.0.0.1:50000", "token", "abcd"),
	}

	raw, err := proto.Marshal(&ds2pb.RequestRegisterPowerStoneData{
		CharacterId: proto.Uint32(2),
		Increment:   proto.Uint32(100),
		Data:        []byte{0x01, 0x02},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleRegisterPowerStoneData(cs.boundLog(), cs, raw); err != nil {
		t.Fatal(err)
	}

	out := logs.String()
	rec := requireSingleRecord(t, out, "power stone score registered")
	for _, k := range []string{"service", "peer", "token", "player_id", "psn_id", "character_id", "target_character_id"} {
		if n := countLogKey(rec, k); n != 1 {
			t.Errorf("registration record: %s appears %d times, want 1: %s", k, n, rec)
		}
	}
	if !strings.Contains(rec, "character_id=5") || !strings.Contains(rec, "target_character_id=2") {
		t.Errorf("registration record: own slot and named slot must both appear with their values: %s", rec)
	}
}

// dialEstablished drives the reliable-UDP handshake to completion, the same
// way establishAndPing does, and hands back the live client side.
func dialEstablished(t *testing.T, tok authtoken.Token, key []byte, addr *net.UDPAddr) (*net.UDPConn, *frpgcipher.ClientUDPCipher, *rudp.Session) {
	t.Helper()

	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	cipher, err := frpgcipher.NewClientUDPCipher(key, tok)
	if err != nil {
		t.Fatal(err)
	}

	sess := rudp.NewClientSession("identitytest", func(reliable []byte, connectionPrefix bool) error {
		sealed, err := cipher.Seal(reliable, connectionPrefix)
		if err != nil {
			return err
		}
		_, err = conn.Write(sealed)
		return err
	})
	sess.Connect()

	readBuf := make([]byte, 4096)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.State() != rudp.StateEstablished {
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, err := conn.Read(readBuf)
		if err != nil {
			if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
				t.Fatalf("read failed: %v", err)
			}
			if err := sess.Pump(); err != nil {
				t.Fatalf("client pump failed: %v", err)
			}
			continue
		}
		pt, _, err := cipher.Open(readBuf[:n])
		if err != nil {
			t.Fatalf("server datagram failed to decrypt: %v", err)
		}
		if len(pt) == 0 {
			t.Fatal("server datagram decrypted to an empty payload")
		}
		sess.Feed(pt)
		if err := sess.Pump(); err != nil {
			t.Fatalf("client pump failed: %v", err)
		}
	}
	if sess.State() != rudp.StateEstablished {
		t.Fatalf("client session did not establish: state=%v", sess.State())
	}
	return conn, cipher, sess
}

// waitForReply sends one request and waits for any message back. drain logs
// handler lines under the same lock it holds while queueing the reply, so the
// capture buffer is complete by the time a message arrives.
func waitForReply(t *testing.T, conn *net.UDPConn, cipher *frpgcipher.ClientUDPCipher, sess *rudp.Session, mc *rudp.MessageConn, op Opcode, payload []byte) {
	t.Helper()

	mc.SendRequest(uint32(op), payload)
	readBuf := make([]byte, 4096)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := sess.Pump(); err != nil {
			t.Fatalf("client pump failed: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, err := conn.Read(readBuf)
		if err == nil {
			pt, _, err := cipher.Open(readBuf[:n])
			if err != nil {
				t.Fatalf("server datagram failed to decrypt: %v", err)
			}
			sess.Feed(pt)
		} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
			t.Fatalf("read failed: %v", err)
		}
		_, ok, err := mc.Recv()
		if err != nil {
			t.Fatalf("message recv failed: %v", err)
		}
		if ok {
			return
		}
	}
	t.Fatal("server never answered")
}
