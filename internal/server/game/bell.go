package game

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2pb"
)

// The bell broadcast subsystem: hearing that a belfry duel ended somewhere else.
//
// Two directions meet here. Inbound, 0x03EE arrives when a Bell Keeper beats the
// host and the bell tolls; outbound, 0x03EF is the server telling other clients
// to play the toll. Who is sent it is decided by distance from the bell rung
// (bellrange.go): the client cannot tell which bell rang, so a Luna toll
// delivered to someone standing in Sol plays Sol's bell.
//
// The synthetic toll at the bottom of this file exists to prove the outbound
// path works at all, and is the only way to test 0x03EF without a live duel.

// handleNotifyRingBell records a bell ring.
//
// The name is NOT inherited from the PC protos — it is in this binary. The
// message's GetTypeName (v1.10 vtable 0x1CE1B60 slot 2) returns the literal
// "Frpg2RequestMessage.RequestNotifyRingBell".
//
// Pulling a belfry lever as an ordinary player does NOT send this. A player rang
// Belfry Sol, and later Belfry Luna five times consecutively, with full packet
// logging on, and no 0x03EE arrived — because the lever is not interactive at
// all until a covenant defender has beaten the host. See THE FULL CHAIN below.
//
// The decompilation explains why. The send at 0x15D0178 is reached only from a
// data-driven script command interpreter, gated on command id 130631 (0x1FE47).
// That constant occurs EXACTLY ONCE in the whole executable — at the dispatcher
// comparison — so there is no second producer and no table. Both v1.00 and v1.10
// are instruction-for-instruction identical here, so this is not a version
// difference.
//
// THE SCRIPT SIDE IS NOW CONFIRMED TOO. The PS3 GameData archive is a plain
// unencrypted BXF4 pair and can be read directly (tools/gamedata/bhf4.py).
// Scanning all 475 EzState scripts for command 130631 finds it in exactly two:
//
//	ezstate\event_m10_16_00_00.esd   Belfry Luna   x2
//	ezstate\event_m10_19_00_00.esd   Belfry Sol    x2
//
// and nowhere else in the game. So the opcode IS reachable in retail, it IS the
// bell, and it is issued only in the two belfries. Both call sites in a file are
// byte-identical, so which one runs cannot be told apart without an EzState
// decompiler.
//
// A scan of the archive does settle it, although the entries are compressed:
// the index is plaintext and carries every filename.
//
// OBSERVED LIVE 2026-08-06, the first and so far only time in this project:
//
//	payload_hex = 08 80 8f ec 04 12 00
//
// which is field 1 = 10160000 (Belfry Luna's map id) and field 2 empty. That is
// EXACTLY the shape reconstructed from the serialiser before any frame had ever
// been seen — `08 <varint mapid> 12 00` — so the decompiled payload layout is
// confirmed byte for byte, including that field 2 is always sent empty.
//
// The sequence it arrived in:
//
//	02:48:46  Bell Keeper session forms in Belfry Luna (kind 14)
//	02:50:10  the HOST dies; the Bell Keeper reports the kill
//	02:50:17  the HOST's client sends 0x03EE, 6.3s later
//
// THE FULL CHAIN, confirmed by the player who did it:
//
//  1. a covenant defender is summoned into a belfry
//  2. the defender defeats the host — the lever CANNOT be pulled before this,
//     the prompt simply is not offered
//  3. the lever becomes usable and someone pulls it
//  4. 0x03EE is sent
//
// Both halves matter and neither is sufficient alone. Host death only ENABLES
// the lever; pulling it is what sends. That is why an identical host death eight
// minutes earlier — same pair, same session kind, same map — produced nothing:
// nobody pulled the lever afterwards. It also retires every earlier theory here,
// all of which had a living player ringing a bell that was never interactive.
//
// The frame came from the session HOST's client, not the defender who pulled the
// lever. The bell is an object in the host's world, so the host's client owns
// and reports the world event whoever triggers it. INFERRED from one capture,
// but it is the natural reading and nothing contradicts it.
//
// So the message is exactly what its name says, and the mechanic is the toll
// announcing a successful defence — which is also why players heard bells with
// no invasion of their own underway. They were hearing someone else's belfry
// duel end.
//
// The send branch is gated behind 「ホスト死亡判定」 — host death determination —
// and the bell object's action prompt is disabled from map load until that same
// condition holds. A living player, alone or in a session, has no path to it.
// The name is confirmed from FromSoftware's own .edd command dictionaries and
// the executable's RTTI string, so the message really is the bell; only the
// assumption about what rings it was wrong.
//
// That is the actual DS2 mechanic: the bell TOLLS WHEN SOMEONE DIES in a belfry
// duel. It also finally explains the long-standing player reports of hearing
// bells with no invasion of their own in progress — they are hearing a Bell
// Keeper fight end somewhere else, which is why it sounded mysterious and why it
// never correlated with anything the listener was doing.
//
// This retires two theories that fit the evidence and were both wrong: that the
// script fires once on a first ring, and that the guard merely required an
// active multiplayer session. A player rang Belfry Luna five times solo, and
// later once more with a Bell Keeper session live in their world, and neither
// produced a packet.
//
// CAUTION on the earlier claim here that command 130631 appeared in five files
// across the DLC archive, including two AI scripts and Brightstone Cove
// Tseldora. Those were COINCIDENTAL BYTE MATCHES. A full structural parse of
// those scripts visited every command entry (760/760 and 768/768) and found no
// real uses. Raw byte scanning with tools/gamedata/bhf4.py grep32 over-reports;
// only a structural parse settles whether a hit is a command id.
//
// Payload, recovered from the serialiser rather than guessed:
//
//	field 1  uint32, the current map id in DS2's decimal convention
//	         (m10_02_00_00 -> 10020000), from the same helper that feeds
//	         RequestNotifyJoinGuestPlayer
//	field 2  bytes, and the only caller always constructs it EMPTY
//
// So a real frame would be just: 08 <varint mapid> 12 00.
//
// On the "I can hear other players ringing bells" reports, which are real and go
// back to 2014: there IS a server-to-client broadcast for this. Opcode 0x03EF is
// PushRequestNotifyRingBell — confirmed by GetTypeName — and the client has a
// handler for it. It is not a session-disconnect push, and ghost replay does
// not explain the reports: a dedicated push does. Its four fields (uint32,
// uint32, uint32, bytes) are described below, above broadcastBellToll.
//
// This opcode remains definitively NOT the event-chest trigger.
func (s *Service) handleNotifyRingBell(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestNotifyRingBell
	if err := proto.Unmarshal(payload, &req); err != nil {
		// Not fatal. This is a notify with no reply, and the raw bytes below are
		// worth more than the session is worth dropping over.
		log.Warn("BELL RUNG but did not parse",
			"payload_hex", fmt.Sprintf("%x", payload))
		return nil, nil
	}

	// Raw hex stays: only one frame has ever been seen, so a second that differs
	// is the most interesting thing that could happen here.
	log.Info("BELL RUNG",
		"map_id", req.GetField_1(),
		"blob_bytes", len(req.GetField_2()),
		"payload_hex", fmt.Sprintf("%x", payload))

	s.broadcastBellToll(log, cs, req.GetField_1())
	return nil, nil
}

// broadcastBellToll relays a toll to every other connected player.
//
// This is what makes a bell audible to people who are not in the belfry, and it
// is the mechanism behind the long-standing reports of hearing bells with no
// invasion of one's own underway.
//
// THIS WORKS, CONFIRMED IN GAME 2026-08-06. A player who was not in the belfry
// session, and not in the belfry, HEARD THE BELL when the server sent this.
//
// The test was clean: the two other clients were muted at the OS level, so the
// only machine capable of producing sound was the listener's own, and it was a
// recipient of the push rather than a participant in the fight. Their client
// played a bell because of this message and nothing else.
//
// THAT REFUTES A DECOMPILATION RESULT, and the refutation is worth keeping
// because the analysis was careful and still wrong. It found the handler
// (v1.10 0x15D0528) testing a listener pointer at manager+0x80, saw the
// constructor null it (0x15CFC9C), searched for stores to that offset and found
// none anywhere in the net library, and checked all 219 call sites of the
// manager accessor without finding a write. It concluded the frame was dropped
// before parsing and the feature was receive-side dead — while flagging, to its
// credit, that a store it could not attribute was the residual risk. That store
// exists. Static "nothing ever writes this" is a claim about what the analysis
// could find, not about the program.
//
// WHAT THE SERVER SENDS (broadcastBellToll), and how well each value is
// understood:
//
//	field 1  the push id. CONFIRMED from the binary.
//	field 2  the player id of the host whose client reported the ring (the
//	         0x03EE sender). CONFIRMED from FromSoftware captures 2026-08-07.
//	field 3  the ringing bell's map id, lifted from the reporting host's own
//	         0x03EE. CONFIRMED from the same captures (27 tolls).
//	field 4  an empty byte string, as in every captured toll.
//
// EVERY FIELD OF THIS MESSAGE IS INERT ON PS3. The body is never read.
//
// The consumer was resolved by breakpoint (CTR at the dispatch gave 0x68BCC8, a
// pointer-to-member thunk, forwarding to the real handler at v1.10 0x6E4F14 /
// v1.00 0x6AD174). That function takes the payload pointer and size as arguments
// and NEVER REFERENCES EITHER — verified across the whole function in both
// builds. Its entire effect is:
//
//	this->0x10 = 1       a boolean latch
//
// A per-frame poll then does TestAndClear on that latch and forwards it, and the
// script running in the loaded map asks IsBellRung() — the same script-command
// interpreter that sends 0x03EE in the first place.
//
// SO THE MAP SPECIFICITY IS SCRIPT-DRIVEN, NOT MESSAGE-DRIVEN. A synthetic toll
// carrying 10160000 was heard in the Lost Bastille and nowhere else, and this
// file previously recorded that as "field 2 is the map and the client filters on
// it". The observation is real; that explanation is wrong. Nothing reads field
// 2. Lost Bastille's script asks whether a bell rang; scripts in other maps do
// not ask, so nothing plays.
//
// Consequences worth knowing:
//
//   - The invented values in fields 3 and 4 carry no risk, and equally no
//     meaning. Field 2 is kept as that map id only so a PC client or a
//     future consumer would have it — nothing on PS3 acts on it.
//   - THE LATCH IS A BOOLEAN, NOT A COUNTER. Two pushes arriving between script
//     polls collapse into one toll, so a burst of genuine rings under-reports.
//
// Still unknown: whether the polling script uses map or bell identity from its
// own local state. That lives in the event-script data rather than the
// executable, so it is the one place a Luna/Sol distinction could hide.
//
// What the handler does, recovered statically and now known to run: field 1 is
// never read at all; fields 2 and 3 are copied into a 24-byte payload struct
// (+0x00 and +0x04) with no comparison of any kind — notably no map check, which
// is why a listener in a different map still hears it; field 4 is copied into a
// vector at +0x08 and freed immediately after dispatch, so a consumer keeping it
// must copy it. The dispatch is a shared net-library event-sink idiom used by
// eleven managers: sink->vtable[slot 3](sink, eventIndex, payload, size), this
// one with eventIndex 0 and size 24.
//
// EMPIRICALLY PINNED by the 2026-08-06 live test, before the field order was
// known from captures: a toll sent with field 2 = a map id, field 3 = 0 and
// field 4 = empty still played, in a map the listener was not in. That matches
// the consumer resolved at the dispatch bctrl (v1.10 0x15D0924, v1.00
// 0x15667DC; see above), which never reads the payload.

// Sent to everyone EXCEPT the sender of the 0x03EE.
//
// Note who that is: the INVADER pulls the lever, but the HOST's client is
// authoritative for its own world, so the HOST is what sends 0x03EE and what
// gets excluded here. The invader who actually rang it hears the toll like
// anyone else standing in the area. Their own client already played the bell
// locally, and a relay would give them a second one.
func (s *Service) broadcastBellToll(log *slog.Logger, from *clientSession, mapID uint32) {
	mode := bellBroadcast()
	if mode == bellBroadcastDisabled {
		return
	}
	// FIELD ASSIGNMENT TAKEN FROM REAL CAPTURES (2026-08-07).
	//
	// A live push from FromSoftware's own server, read off the wire with the
	// session key, is byte for byte:
	//
	//	08 ef07        field 1 = 1007 = 0x03EF, the push id
	//	10 a8e8c501    field 2 = a server-assigned player id
	//	18 808fec04    field 3 = 10160000, the ringing bell's MAP id
	//	22 00          field 4 = empty bytes
	//
	// Field 2 is the HOST of the world the bell rang in — the client that
	// REPORTED the ring, not the player who pulled the lever.
	//
	// The invader is who actually rings the bell, having beaten the host; the
	// host's client is authoritative for its own world, so the host is what
	// emits 0x03EE and what this field names. It is not "the ringer".
	//
	// A capture settled the identity within one session: a Bell Keeper visitor
	// push (0x3CC) invited that client into host 2350487's world at map 10160000,
	// and the toll that followed carried f2=2350487 f3=10160000 — same host, same
	// map. The receiving client's own id was 3473926, so it is not the recipient's
	// id either.
	//
	// The server sends the 0x03EE sender's id because the host is not threaded through
	// here — for a real belfry ring those are the same player anyway. The
	// client never reads the body — it sets a boolean latch — so this affects
	// nothing observable, but do not mistake it for a faithful reproduction.
	// See tasks/bell-broadcast.md.
	body, err := proto.Marshal(&ds2pb.PushRequestNotifyRingBell{
		PushMessageId: ds2pb.PushMessageId_PushID_PushRequestNotifyRingBell.Enum(),
		Field_2:       proto.Uint32(from.playerID),
		Field_3:       proto.Uint32(mapID),
		Field_4:       []byte{},
	})
	if err != nil {
		log.Warn("failed to build PushRequestNotifyRingBell", "err", err)
		return
	}

	// Who is sent it: bellRecipient (bellrange.go). Without a filter the WRONG
	// BELL RINGS: the push sets a latch and whichever belfry map is loaded
	// plays its own bell, so a Luna toll delivered in Belfry Sol plays Sol's
	// bell (seen on PS3, 2026-08-08). DSO_BELL_BROADCAST=everyone turns the filter
	// off for testing.
	counts := map[string]int{}
	var sent int
	for _, other := range s.sessions {
		if !other.identified() || other.playerID == from.playerID {
			continue
		}
		ok, why := bellRecipient(mode, mapID, &other.profile)
		counts[why]++
		if !ok {
			continue
		}
		other.conn.SendPush(body)
		sent++
	}
	log.Info("broadcast bell toll",
		"reporting_host_player_id", from.playerID, "map_id", mapID,
		"push_id", fmt.Sprintf("%#04x", int(ds2pb.PushMessageId_PushID_PushRequestNotifyRingBell)),
		"mode", mode.String(), "recipients", sent, "by_reason", counts,
		"payload_bytes", len(body))
}

// maybeSendTestBellToll fires a synthetic toll on a timer, when
// DSO_BELL_TEST_SECONDS is set to a positive number.
//
// This exists to remove a confound that a real bell cannot. When a player rings
// a bell, THEIR client plays the sound locally no matter what the network does —
// and if that client shares speakers with another (a VM whose audio routes to
// the host, say), a listener can hear a bell that never crossed the wire. A
// server-generated toll with nobody ringing anything anywhere is the only clean
// test of whether 0x03EF does anything on the receiving end.
//
// Off unless explicitly set. DSO_BELL_TEST_BELFRY picks the bell it rings, and
// DSO_BELL_BROADCAST picks who is sent it, as for a real ring: distance tests
// the range rule, everyone sends it to every player. Nobody is excluded, since there is no
// reporting host.
func (s *Service) maybeSendTestBellToll(log *slog.Logger) {
	every := testBellInterval()
	mode := bellBroadcast()
	if every <= 0 || mode == bellBroadcastDisabled {
		return
	}
	if !s.lastTestBell.IsZero() && time.Since(s.lastTestBell) < every {
		return
	}
	s.lastTestBell = time.Now()

	mapID := testBellBelfry()

	body, err := proto.Marshal(&ds2pb.PushRequestNotifyRingBell{
		PushMessageId: ds2pb.PushMessageId_PushID_PushRequestNotifyRingBell.Enum(),

		// Field 2 is the REPORTING HOST's player id — the invaded player whose
		// client emitted the 0x03EE after dying. A synthetic toll has no host,
		// so this is deliberately ZERO rather than a borrowed player id.
		// Inventing a real-looking id would put a lie in the one field of this
		// message whose meaning is actually established (27 captured tolls), and
		// anyone reading a log afterwards would take it at face value.
		Field_2: proto.Uint32(0),

		// Field 3 is the map id of the belfry rung. Settled from the same 27
		// tolls: 10 of 10 Luna carried 10160000 and 17 of 17 Sol carried
		// 10190000. This used to send 101640, a CELL id, from a period when
		// field 2 was believed to be the map and field 3 unknown. Both readings
		// were wrong; the code that sends real tolls was already right.
		Field_3: proto.Uint32(mapID),

		// Empty in all 27 captured tolls, mirroring the empty field 2 of the
		// 0x03EE that provokes them.
		Field_4: []byte{},
	})
	if err != nil {
		return
	}
	counts := map[string]int{}
	var sent int
	for _, other := range s.sessions {
		if !other.identified() {
			continue
		}
		ok, why := bellRecipient(mode, mapID, &other.profile)
		counts[why]++
		// One line per player, so a walk can be matched against what was
		// heard: where the server thought they were, and how far that is.
		attrs := []any{"player_id", other.playerID, "sent", ok, "reason", why,
			"area", other.profile.onlineArea}
		if other.profile.hasPosition {
			p := other.profile.position
			attrs = append(attrs, "x", p[0], "y", p[1], "z", p[2])
			if e, known := bellEmitters[mapID]; known {
				audible, d := e.audibleFrom(p[0], p[1], p[2])
				attrs = append(attrs, "emitter", e.name, "distance_from_sphere", d,
					"audible_by_distance", audible)
			}
		}
		log.Info("TEST bell toll recipient", attrs...)
		if !ok {
			continue
		}
		other.conn.SendPush(body)
		sent++
	}
	if len(counts) > 0 {
		log.Info("TEST bell toll sent with no bell rung anywhere",
			"claimed_map_id", mapID, "mode", mode.String(),
			"recipients", sent, "by_reason", counts, "reporting_host", 0)
	}
}

func testBellInterval() time.Duration {
	n, err := strconv.Atoi(os.Getenv("DSO_BELL_TEST_SECONDS"))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}
