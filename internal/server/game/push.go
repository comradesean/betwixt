package game

import (
	"fmt"
	"log/slog"

	"google.golang.org/protobuf/proto"
)

// sendPush is the single-target push ritual in one place: marshal, send, log.
//
// Every server push repeats the same steps — build a ds2pb.PushRequestX with
// its PushMessageId enum, proto.Marshal, handle the error, conn.SendPush,
// log what went out — and the duplication was the point of consolidation.
// The variation points are the message and the info-log
// fields; everything else is now uniform, including the marshal-failure path:
// one warn naming the message's Go type, and no send. The old per-site warn
// texts ("failed to build PushRequestX") carried the same information as
// the %T field here.
//
// payload_bytes is appended to every info log. It used to appear at some
// sites and not others; the size of what actually went on the wire is worth
// having uniformly, and it is the one field every push log wants.
//
// Deliberately NOT covered — these stay inline, because the ritual they
// perform is genuinely different, not just differently worded:
//
//   - Broadcast loops with per-recipient filtering or their own accounting:
//     the bell tolls in bell.go (a regional filter skips out-of-region
//     players and counts them separately), the unfiltered test bell beside
//     it, and the client relay in relay.go (a client-authored body forwarded
//     verbatim to named recipients, counting delivered and offline apart).
//     They marshal once and send to many; routing each recipient through
//     this helper would re-marshal per recipient and log per recipient,
//     which is both slower and noisier.
//   - The five handler sites that must fail the request when the marshal
//     fails — summon sign (sign.go), quick-match join (quickmatch.go),
//     mirror-knight summon (mirrorknight.go), visit (visitor.go), break-in
//     target (breakin.go): those return the error to the dispatcher so the
//     client gets a failed response, where this helper warns and continues.
//     Swapping them over would change what the client sees on a marshal
//     failure.
//
// Broadcasts of an already-marshaled body to an aware-of set — the sign,
// quick-match and mirror-knight removal pushes — go through broadcastPush
// below, which shares their loop shape without this helper's per-target
// marshal.
//
// Does not take s.mu; callers' locking rules are unchanged.
func (s *Service) sendPush(log *slog.Logger, target *clientSession, m proto.Message, what string, args ...any) {
	body, err := proto.Marshal(m)
	if err != nil {
		log.Warn("push marshal failed",
			"err", err,
			"push_type", fmt.Sprintf("%T", m),
			"target_player_id", target.playerID)
		return
	}
	target.conn.SendPush(body)
	log.Info(what, append(args, "payload_bytes", len(body))...)
}

// broadcastPush is the broadcast form of the push ritual: one already-marshaled
// body to every live session in awareOf except the owner, one aggregate log.
//
// The removal pushes — sign, quick-match, mirror-knight sign — each tell
// everyone who saw a registration that it is gone, so it leaves their world
// immediately rather than at their next poll. They differ only in the body and
// the log fields, so the loop lives here; each call site keeps its own
// marshal, its own warn-on-failure and its own log line. The recipient count
// is appended to that line, and the line is only logged when at least one
// recipient was reached.
//
// Does not take s.mu; callers' locking rules are unchanged — it calls
// sessionForPlayerLocked, which requires the lock the callers of the removal
// pushes already hold.
func (s *Service) broadcastPush(log *slog.Logger, body []byte, ownerID uint32, awareOf map[uint32]bool, what string, args ...any) {
	sent := 0
	for playerID := range awareOf {
		if playerID == ownerID {
			continue
		}
		if target, live := s.sessionForPlayerLocked(playerID); live {
			target.conn.SendPush(body)
			sent++
		}
	}
	if sent > 0 {
		log.Info(what, append(args, "recipients", sent)...)
	}
}
