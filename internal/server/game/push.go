package game

import (
	"fmt"

	"google.golang.org/protobuf/proto"
)

// sendPush is the single-target push ritual in one place: marshal, send, log.
//
// Every server push repeats the same steps — build a ds2pb.PushRequestX with
// its PushMessageId enum, proto.Marshal, handle the error, conn.SendPush,
// log what went out — and the duplication was the point of consolidation
// (research S4). The variation points are the message and the info-log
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
//   - Broadcast loops (bell tolls in bell.go, the sign / quick-match / mirror
//     knight removal pushes): marshal once, send to N recipients, one
//     aggregate log line with a recipient count. Routing each recipient
//     through this helper would re-marshal per recipient and log per
//     recipient, which is both slower and noisier.
//   - Handler sites that must fail the request when the marshal fails
//     (break-in target, quick-match join, mirror-knight summon): those
//     return the error to the dispatcher so the client gets a failed
//     response, where this helper warns and continues. Swapping them over
//     would change what the client sees on a marshal failure.
//
// Does not take s.mu; callers' locking rules are unchanged.
func (s *Service) sendPush(log logger, target *clientSession, m proto.Message, what string, args ...any) {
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
