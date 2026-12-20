package game

import (
	"bytes"
	"context"
	"crypto/rand"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/crypto/frpgcipher"
	"github.com/sstreight/dso/internal/frpg/rudp"
	"github.com/sstreight/dso/internal/server/authtoken"
	"github.com/sstreight/dso/internal/server/store"
)

// syncBuffer is a bytes.Buffer whose writes and reads are mutually excluded.
// The service logs from its own goroutines while the test reads the result,
// and an unsynchronized buffer is a data race; these tests run under -race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newCapturedTestService mirrors newTestService but takes the config and a
// capturing logger, so a test can assert on what the service logs.
func newCapturedTestService(t *testing.T, cfg config.Config, log *slog.Logger) (authtoken.Token, []byte, *net.UDPAddr) {
	t.Helper()

	probe, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.LocalAddr().(*net.UDPAddr).Port
	_ = probe.Close()

	cfg.BindAddress = "127.0.0.1"
	cfg.GamePort = port

	tokens := authtoken.NewRegistry()

	var tok authtoken.Token
	if _, err := rand.Read(tok[:]); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	tokens.Add(tok, key)

	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(cfg, log, tokens, st)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = svc.Serve(ctx) }()

	addr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	waitForListener(t, addr)
	return tok, key, addr
}

// establishAndPing drives the reliable-UDP handshake and sends one ServerPing,
// waiting for the server's reply. The reply is the proof that drain processed
// the message, so the absence of the dispatch lines below means gating rather
// than a message that never arrived.
func establishAndPing(t *testing.T, tok authtoken.Token, key []byte, addr *net.UDPAddr) {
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

	sess := rudp.NewClientSession("testclient", func(reliable []byte, connectionPrefix bool) error {
		sealed, err := cipher.Seal(reliable, connectionPrefix)
		if err != nil {
			return err
		}
		_, err = conn.Write(sealed)
		return err
	})
	sess.Connect()

	// Drive the handshake to completion, as TestSessionEstablishes does.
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

	// One ping, then wait for the reply. drain logs both dispatch lines
	// before the reply packet can reach the wire (the send queue is flushed
	// under the same lock drain holds), so by the time the reply is in hand
	// the log buffer is complete.
	mc := rudp.NewMessageConn(sess)
	mc.SendRequest(uint32(opServerPing), nil)
	deadline = time.Now().Add(5 * time.Second)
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
		msg, ok, err := mc.Recv()
		if err != nil {
			t.Fatalf("message recv failed: %v", err)
		}
		if ok {
			if msg.Type != rudp.MsgReply {
				t.Fatalf("expected a reply, got message type %#04x", msg.Type)
			}
			return
		}
	}
	t.Fatal("server never answered the ping")
}

// TestDispatchLinesAreGated pins the DSO_LOGGING_DISPATCH contract: the
// per-message "game message"/"game reply sent" lines exist only when the flag
// is on, while lifecycle lines ("game session opened") stay at Info ungated.
func TestDispatchLinesAreGated(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dispatch bool
		want     bool
	}{
		{"off by default", false, false},
		{"on demand", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs syncBuffer
			log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))

			cfg := config.Default()
			cfg.LogDispatch = tc.dispatch

			tok, key, addr := newCapturedTestService(t, cfg, log)
			establishAndPing(t, tok, key, addr)

			out := logs.String()
			if !strings.Contains(out, "game session opened") {
				t.Error("'game session opened' is missing: lifecycle lines must stay at Info ungated")
			}
			if got := strings.Contains(out, "game message"); got != tc.want {
				t.Errorf("'game message' present = %v, want %v", got, tc.want)
			}
			if got := strings.Contains(out, "game reply sent"); got != tc.want {
				t.Errorf("'game reply sent' present = %v, want %v", got, tc.want)
			}
		})
	}
}
