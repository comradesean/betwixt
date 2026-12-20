// Package game implements the Frpg2 game service (UDP). After the auth service
// hands a client a game-server address and an 8-byte auth token, the client
// opens a reliable-UDP session here.
//
// Every client->server datagram is prefixed with that token in the clear, which
// is what lets a connectionless listener demux datagrams and find the per-client
// CWC key before it can decrypt anything. Sessions are keyed by source address;
// the token is re-checked on every datagram so a peer cannot drift onto another
// client's session.
//
// Message handling is registry-driven. Every opcode the server answers is one
// entry in the routes map (built by newRoutes in boot.go): the handler
// function that answers it, plus a silent flag for the opcodes we deliberately
// answer with no reply, so they are not mistaken for unimplemented ones. The
// registry routes 66 opcodes, and adding one is a single entry plus its
// handler — there is no second structure to keep in step. Messages no route
// claims are logged with their payload rather than answered: the client
// tolerates silence better than a malformed reply, and the capture is what
// any remaining handlers get built from.
package game

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/crypto/frpgcipher"
	"github.com/sstreight/dso/internal/frpg/rudp"
	"github.com/sstreight/dso/internal/proto/ds2pb"
	"github.com/sstreight/dso/internal/server/authtoken"
)

const (
	// maxDatagram bounds a single read. Frpg2 datagrams are far smaller; this
	// is only a guard against a hostile or corrupt length.
	maxDatagram = 4096
	// pumpInterval drives retransmits, heartbeats and connection timeouts.
	pumpInterval = 100 * time.Millisecond
	// sessionIdle is how long a session may go without a datagram before it is
	// dropped and its slot reclaimed.
	sessionIdle = 60 * time.Second
)

// Service is the game UDP service.
type Service struct {
	cfg config.Config
	log *slog.Logger

	// tokens resolves a client's auth token to the CWC key protecting its
	// session. Held as a narrow interface, so the dependency says what this
	// service actually needs from auth.
	tokens TokenRegistry

	// routes is the opcode registry: which opcodes are routed and what each
	// does (table in boot.go). Built once in New, read-only after — drain
	// reads it under s.mu on every message, and concurrent reads of a
	// fully-built map are safe while mutation would not be.
	routes map[Opcode]route

	mu       sync.Mutex
	sessions map[string]*clientSession // keyed by remote address

	// store persists blood messages, players, characters and the leaderboard. Ghosts and bloodstains stay in memory: they
	// are high-volume and disposable, and the reference keeps them memory-only by
	// default too. Each has its own lock, so none of these may be touched while
	// holding s.mu... except the store, whose calls are short and serialized by
	// SQLite anyway.
	store       PersistedState
	ghosts      *ghostStore
	bloodstains *bloodstainStore
	signs       *signStore
	// mirrorKnight holds Belfry Sol arena signs. A separate store from signs
	// because the two are listed by different rules — arena signs have no area or
	// cell to filter on — and its ids come from a disjoint range so the client
	// cannot confuse one system's sign id for the other's.
	mirrorKnight *signStore
	// quickMatch holds Undead Match arena registrations. Unlike the brokered
	// modes this one is advertised and therefore stateful.
	quickMatch *quickMatchStore

	// lastTestBell paces the synthetic bell toll used to test whether the client
	// reacts to 0x03EF at all. Only used when DSO_BELL_TEST_SECONDS is set.
	lastTestBell time.Time
}

// clientSession is one client's reliable-UDP session and its crypto state.
type clientSession struct {
	token     authtoken.Token
	cipher    frpgcipher.UDPCipher
	sess      *rudp.Session
	conn      *rudp.MessageConn
	lastSeen  time.Time
	lastState rudp.State

	// log carries this session's connection context — service, peer, token —
	// derived once at creation. boundLog layers the session's identity on top.
	log *slog.Logger

	// Identity, populated by RequestWaitForUserLogin.
	accountID string
	playerID  uint32
	// characterID is the slot assigned by RequestUpdateLoginPlayerCharacter.
	characterID uint32
	// status is the latest AllStatus blob from RequestUpdatePlayerStatus, kept
	// verbatim because we decode only a fraction of it.
	status []byte
	// profile is that blob reduced to the fields matchmaking needs, refreshed on
	// every status update. Zero until the first one arrives, which is why the
	// filters treat an unknown profile as unmatchable rather than as a wildcard:
	// a player we know nothing about is exactly who we should not be offering.
	profile matchProfile

	// areaID is where the player currently is; see rememberArea.
	areaID uint32

	// breakInType is the invasion type of this player's most recent break-in
	// attempt; see rememberBreakInType.
	breakInType ds2pb.BreakInType

	// done is closed when the session is dropped.
	//
	// Anything that sleeps before sending has to watch it. The resource pushes
	// are spaced seconds apart on purpose, so without this a player who quits
	// during the run leaves a goroutine writing into a session nobody is on the
	// other end of — and worse, a fast relog would overlap two runs and break the
	// spacing that exists to stop the client discarding a push.
	done     chan struct{}
	doneOnce sync.Once
}

// close marks the session finished. Safe to call more than once.
func (cs *clientSession) close() {
	cs.doneOnce.Do(func() {
		if cs.done != nil {
			close(cs.done)
		}
	})
}

// The methods below own clientSession's lifecycle transitions: each is the one
// place its field changes, so no caller can half-update the session or reach
// past an invariant. None of them takes s.mu — every caller already holds it
// (the drain loop and pumpOnce both do), and Go's mutexes are not reentrant.
//
// Caller holds s.mu; these must not re-acquire it.

// setIdentity records who this session is: the account that logged in and the
// player id everything downstream is keyed by.
//
// The id is persisted and stable: the same account always gets the same player
// id. Player ids appear in blood messages, signs and the leaderboard, and other
// clients cache them — a per-run id would make all of that point at the wrong
// person after a restart.
//
// Caller holds s.mu; this must not re-acquire it.
func (cs *clientSession) setIdentity(accountID string, playerID uint32) {
	cs.accountID = accountID
	cs.playerID = playerID
}

// setCharacterID records the character slot the client will play as. The slot
// itself is allocated by handleUpdateLoginPlayerCharacter, which owns the
// allocation rules; this only records the result.
//
// Caller holds s.mu; this must not re-acquire it.
func (cs *clientSession) setCharacterID(characterID uint32) {
	cs.characterID = characterID
}

// boundLog returns the session's connection logger with its identity bound:
// player_id and psn_id, plus character_id once a slot is set. Identity is
// bound on demand rather than stored because setIdentity and setCharacterID
// mutate the session after creation; a stored bound logger would go stale.
// The account field keeps its Go name; only the log key says psn_id, the
// one vocabulary for the PSN account across services.
//
// It binds even before login, where the zero player_id and empty psn_id
// are themselves information on teardown lines. The dispatch path instead
// gates on identified() and keeps the transport logger pre-login.
func (cs *clientSession) boundLog() *slog.Logger {
	args := []any{"player_id", cs.playerID, "psn_id", cs.accountID}
	if cs.characterID != 0 {
		args = append(args, "character_id", cs.characterID)
	}
	return cs.log.With(args...)
}

// rememberArea records where the player currently is, learned from whichever
// polling request last carried an online_area_id. The status blob presumably
// holds it too, but that is unparsed — and these requests arrive constantly,
// so this is both cheaper and always current.
//
// Caller holds s.mu; this must not re-acquire it.
func (cs *clientSession) rememberArea(areaID uint32) {
	cs.areaID = areaID
}

// rememberBreakInType records the invasion type of this player's most recent
// break-in attempt. RequestRejectBreakInTarget does not carry it, but the
// rejection push alias is mode-specific, so it has to be remembered from the
// attempt.
//
// Caller holds s.mu; this must not re-acquire it.
func (cs *clientSession) rememberBreakInType(breakInType ds2pb.BreakInType) {
	cs.breakInType = breakInType
}

// updateStatus records the latest AllStatus blob: kept verbatim, because we
// decode only a fraction of it, and decoded into the profile that matchmaking
// filters on. Callers that need to report what changed must snapshot the
// profile before calling — applyStatus mutates its maps in place.
//
// Caller holds s.mu; this must not re-acquire it.
func (cs *clientSession) updateStatus(status []byte) {
	cs.status = append(cs.status[:0], status...)
	cs.profile.applyStatus(status)
}

// identified reports whether the session has completed login and holds a
// player id. Everything downstream — signs, matchmaking, the leaderboard — is
// keyed by that id, so a session that is not identified yet is invisible to
// all of it and must be skipped by any loop over sessions.
//
// Caller holds s.mu; this must not re-acquire it.
func (cs *clientSession) identified() bool {
	return cs.playerID != 0
}

// New creates a game service. tokens resolves auth tokens to session keys and
// st persists blood messages; both must be non-nil.
func New(cfg config.Config, log *slog.Logger, tokens TokenRegistry, st PersistedState) *Service {
	s := &Service{
		cfg:          cfg,
		log:          log,
		tokens:       tokens,
		sessions:     make(map[string]*clientSession),
		store:        st,
		ghosts:       newGhostStore(),
		bloodstains:  newBloodstainStore(),
		signs:        newSignStore(),
		mirrorKnight: newSignStoreFrom(firstMirrorKnightSignID),
		quickMatch:   newQuickMatchStore(),
	}
	// Method values bind s; handlers run only after New returns, by which
	// point every field above is set.
	s.routes = newRoutes(s)
	return s
}

// Name implements core.Service.
func (s *Service) Name() string { return "game" }

// Serve runs the UDP listener until ctx is cancelled.
func (s *Service) Serve(ctx context.Context) error {
	addr := fmt.Sprintf("%s:%d", s.cfg.BindAddress, s.cfg.GamePort)
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return fmt.Errorf("listen udp %s: %w", addr, err)
	}
	s.log.Info("game service listening", "addr", addr)

	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()

	go s.pumpLoop(ctx)

	buf := make([]byte, maxDatagram)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("read udp: %w", err)
		}
		datagram := make([]byte, n)
		copy(datagram, buf[:n])
		s.handleDatagram(pc, from, datagram)
	}
}

// handleDatagram demuxes one client->server datagram: find or create the
// session for its token, decrypt, and feed the reliable-UDP layer.
func (s *Service) handleDatagram(pc net.PacketConn, from net.Addr, datagram []byte) {
	tok, ok := frpgcipher.TokenFromDatagram(datagram)
	if !ok {
		s.log.Debug("game: datagram too short to carry a token",
			"peer", from.String(), "bytes", len(datagram))
		return
	}

	cs, err := s.session(pc, from, tok)
	if err != nil {
		// Unknown or expired token: stay silent rather than confirming to an
		// unauthenticated peer that anything is listening.
		s.log.Debug("game: rejecting datagram",
			"peer", from.String(), "token", hex.EncodeToString(tok[:]), "err", err)
		return
	}

	pt, prefix, err := cs.cipher.Open(datagram)
	if err != nil {
		cs.log.Warn("game: datagram failed to decrypt", "err", err)
		return
	}

	log := cs.log
	if s.cfg.DebugRaw {
		log.Info("game raw recv", "bytes", len(pt), "connection_prefix", prefix)
		log.Debug("hexdump", "bytes", len(pt), "hex", hex.Dump(pt))
	}

	s.mu.Lock()
	cs.lastSeen = time.Now()
	cs.sess.Feed(pt)
	s.drain(log, cs)
	s.mu.Unlock()
}

// session returns the session for from/tok, creating it on first sight. The
// token must resolve in the registry, and an existing session's token must
// match, so a peer cannot take over another client's session.
func (s *Service) session(pc net.PacketConn, from net.Addr, tok authtoken.Token) (*clientSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := from.String()
	if cs, ok := s.sessions[key]; ok {
		if cs.token != tok {
			return nil, fmt.Errorf("token mismatch for existing session")
		}
		return cs, nil
	}

	cwcKey, ok := s.tokens.Lookup(tok)
	if !ok {
		return nil, fmt.Errorf("unknown or expired auth token")
	}
	cipher, err := frpgcipher.NewServerUDPCipher(cwcKey)
	if err != nil {
		return nil, fmt.Errorf("build udp cipher: %w", err)
	}

	cs := &clientSession{
		token:  tok,
		cipher: cipher,
		log: s.log.With("service", "game", "peer", key,
			"token", hex.EncodeToString(tok[:])),
		lastSeen: time.Now(),
		done:     make(chan struct{}),
	}
	cs.sess = rudp.NewServerSession(func(reliable []byte, connectionPrefix bool) error {
		sealed, err := cipher.Seal(reliable, connectionPrefix)
		if err != nil {
			return err
		}
		_, err = pc.WriteTo(sealed, from)
		return err
	})
	cs.conn = rudp.NewMessageConn(cs.sess)
	cs.lastState = cs.sess.State()
	s.sessions[key] = cs

	cs.log.Info("game session opened")
	return cs, nil
}

// drain reads whatever the session has decoded and logs it. Caller holds s.mu.
func (s *Service) drain(log *slog.Logger, cs *clientSession) {
	if st := cs.sess.State(); st != cs.lastState {
		log.Info("game session state", "from", cs.lastState.String(), "to", st.String())
		cs.lastState = st
	}
	for {
		msg, ok, err := cs.conn.Recv()
		if err != nil {
			log.Warn("game: message decode failed", "err", err)
			return
		}
		if !ok {
			return
		}
		// The wire boundary: rudp's uint32 message type becomes the typed Opcode
		// here, once. Everything downstream — handleMessage, the registry —
		// speaks Opcode, so a stray bare uint32 can no longer pose as one.
		op := Opcode(msg.Type)
		// Identity binding, per message: login completes inside a handler, so
		// a burst carrying the login message must dispatch its later messages
		// with the identity too. Pre-login the transport logger is kept.
		dispatch := log
		if cs.identified() {
			dispatch = cs.boundLog()
		}
		if s.cfg.LogDispatch {
			dispatch.Info("game message", "type", op.String(),
				"index", msg.Index, "payload_bytes", len(msg.Payload))
		}
		if s.cfg.DebugRaw && len(msg.Payload) > 0 {
			dispatch.Debug("hexdump", "bytes", len(msg.Payload), "hex", hex.Dump(msg.Payload))
		}

		reply, handled, err := s.handleMessage(dispatch, cs, op, msg.Payload)
		if err != nil {
			dispatch.Warn("game: message handler failed",
				"type", op.String(), "err", err)
			continue
		}
		if handled && reply == nil {
			// Deliberately answered with silence; the client expects no reply.
			continue
		}
		if reply == nil {
			// No handler yet. Staying silent is deliberate: the client tolerates
			// an unanswered message better than a malformed reply, and the
			// hexdump above is what the remaining handlers get built from.
			dispatch.Info("game: no handler, not replying",
				"type", op.String())
			continue
		}
		cs.conn.SendReply(msg, reply)
		if s.cfg.LogDispatch {
			dispatch.Info("game reply sent", "type", op.String(),
				"payload_bytes", len(reply))
		}
	}
}

// pumpLoop drives per-session timers (retransmits, heartbeats) and reaps idle
// sessions.
func (s *Service) pumpLoop(ctx context.Context) {
	t := time.NewTicker(pumpInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.pumpOnce()
			// Service context only: the test bell is a global broadcast to every
			// session, so there is no single peer/token to attach.
			s.maybeSendTestBellToll(s.log.With("service", "game"))
		}
	}
}

func (s *Service) pumpOnce() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, cs := range s.sessions {
		// Keep the auth token alive for as long as its session is.
		//
		// The registry's short TTL exists to bound the gap between auth and first
		// connect; it is not meant to expire a token someone is actively playing
		// on. Once a session exists nothing looks the token up again, so it used
		// to expire 30s in — harmless while the session held, but fatal the
		// moment the session dropped for any reason. The client would reconnect,
		// find its token gone, and be stuck on "unknown or expired auth token"
		// until it backed out to the menu and re-authenticated. A recoverable
		// network blip became a hard kick.
		s.tokens.Lookup(cs.token)

		if now.Sub(cs.lastSeen) > sessionIdle {
			cs.boundLog().Info("game session idle, dropping")
			s.dropSession(key, cs)
			continue
		}
		if err := cs.sess.Pump(); err != nil {
			d := cs.sess.Diag()
			cs.boundLog().Warn("game: session pump failed",
				"err", err,
				"stuck_seq", d.StuckSeq, "peer_acked", d.Acked,
				"pending", d.Pending, "racks", d.RACKs,
				"hole_misses", d.HoleMisses, "unknown_opcodes", d.UnknownOpcodes)
			s.dropSession(key, cs)
			continue
		}
		// Report a session whose send queue has been blocked for a while. A stuck
		// retransmit stops ALL outgoing traffic, so replies are queued and never
		// sent — from the client it looks like the server went quiet, and the
		// first log line today came only when the connection finally died.
		if d := cs.sess.Diag(); d.Retransmitting && d.Tries > 0 && d.Tries%25 == 0 {
			cs.boundLog().Warn("game: send queue blocked on an unacknowledged packet",
				"stuck_seq", d.StuckSeq,
				"peer_acked", d.Acked, "tries", d.Tries, "of", d.MaxTries,
				"pending", d.Pending, "racks", d.RACKs)
		}
		if st := cs.sess.State(); st == rudp.StateClosed {
			cs.boundLog().Info("game session closed")
			s.dropSession(key, cs)
		}
	}
}

// dropSession removes a session and cleans up anything that referenced it.
//
// A departing host's summon signs must go with them: otherwise the sign lingers
// in other players' worlds and summoning it fails in a way that looks like a
// server bug rather than a player who logged off. Caller holds s.mu.
func (s *Service) dropSession(key string, cs *clientSession) {
	// Tell the client before we forget it. Dropping silently leaves the two
	// sides disagreeing: the client keeps transmitting into a server that has no
	// session for it, and since it believes it is connected it never re-SYNs.
	// Live on 2026-08-05 that cost 52 seconds of a client shouting at a session
	// that no longer existed, turning a recoverable stall into a 4 minute outage.
	if cs.sess != nil {
		cs.sess.SendReset()
	}
	cs.close()
	delete(s.sessions, key)
	if cs.identified() {
		// Route cleanup through the disconnecting session's identity-bound
		// logger so these removal lines carry the same service/peer/token/
		// identity context as every other game line.
		log := cs.boundLog()
		s.dropSignsForPlayer(log, cs.playerID)
		s.dropMirrorKnightSignsForPlayer(log, cs.playerID)
		s.dropQuickMatchForPlayer(log, cs.playerID)
	}
}
