package game

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2pb"
	"github.com/sstreight/dso/internal/server/store"
)

// Power-stone ranking opcodes — the Champion's Tablet.
//
// No item called a "Power Stone" exists in DS2; the protocol name is
// FromSoftware's. In game this is the Victor's Stone in the Undead Purgatory
// area, whose tablet lists the TOP 100 players by Awestones offered, with names.
// That top-100 cap is why the client pages (offset/count) and asks for a record
// count separately, and why submissions carry an increment rather than a total.
//
// The displayed name almost certainly rides in the opaque `data` blob, which we
// store and echo without interpreting.
//
// All four are request/response and must be answered. The board is persisted:
// a leaderboard that resets whenever the server restarts is not a leaderboard.
const (
	opRequestRegisterPowerStoneData         Opcode = 0x03F3
	opRequestGetPowerStoneRanking           Opcode = 0x03F4
	opRequestGetPowerStoneMyRanking         Opcode = 0x03F5
	opRequestGetPowerStoneRankingRecordCoun Opcode = 0x03F8
)

// maxScoreIncrement bounds a single submission.
//
// The client sends an increment, not a total, and nothing validates it. Without
// a bound one modified client could pin the top of a persistent board forever,
// and the damage would outlive the session. Same reasoning as the offline death
// batch.
const maxScoreIncrement = 1000000

// maxRankingPage bounds how many rows one request can pull back. It matches the
// tablet's own top-100 display, and guards against an absurd count building an
// enormous reply.
const maxRankingPage = 100

// NOT A SERVER BUG: the Company of Champions tablet's "Profile" option hangs on
// a loading spinner under RPCS3, and no protocol change can fix it.
//
// The button is not a game-data lookup at all — it calls into the PSN overlay.
// RPCS3's log at the moment it is pressed:
//
//	sceNp TODO: sceNpLookupNpIdAsync(...)
//	sceNp TODO: sceNpLookupPollAsync(...)
//	sceNp TODO: sceNpProfileCallGui(npid=..., handler=..., ...)
//
// All three are unimplemented stubs, so the completion handler never runs and
// the spinner never clears. The adjacent "Confirm" option, which shows Player
// Info from the record we serve, works fine.
//
// Worth recording because it cost a decompilation pass. That pass verified every
// message in this cluster against the binary and found our shapes correct, which
// was useful, but the answer was never on the wire: the client had already
// finished talking to us before the spinner appeared.
//
// powerStoneBlobLen is the size of a real record's opaque blob, measured from
// live submissions (56 bytes, carrying a couple of counters and the player's
// name in UTF-16).
//
// It matters because the client reads a FIXED 50 bytes out of this field with no
// length check, so anything shorter is an out-of-bounds read on its side.
const powerStoneBlobLen = 56

// rankingToProto renders a stored board row for the wire.
func rankingToProto(r *store.PowerStoneRanking) *ds2pb.PowerStoneRankingData {
	return &ds2pb.PowerStoneRankingData{
		PlayerId:    proto.Uint32(r.PlayerID),
		CharacterId: proto.Uint32(r.CharacterID),
		SerialRank:  proto.Uint32(r.SerialRank),
		Rank:        proto.Uint32(r.Rank),
		Score:       proto.Uint32(clampScore(r.Score)),
		Data:        r.Data,
	}
}

// clampScore narrows the stored int64 to the wire's uint32 rather than wrapping.
func clampScore(v int64) uint32 {
	if v < 0 {
		return 0
	}
	if v > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(v)
}

// handleRegisterPowerStoneData records a score submission.
//
// The board is keyed by (player_id, character_id). RequestGetPowerStoneMyRanking
// names only a character, but character_id is the client's local slot number —
// every player has a character 1 — so the caller's player id supplies the rest of
// the key, which is what the reference does too. Keying on character_id alone
// would merge every player's first character into one board entry.
func (s *Service) handleRegisterPowerStoneData(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestRegisterPowerStoneData
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestRegisterPowerStoneData: %w", err)
	}

	// The slot the request names goes under target_character_id: the bound
	// logger supplies the session's own slot as character_id, and the two are
	// different keys on purpose — the request carries its slot explicitly.
	inc := int64(req.GetIncrement())
	if inc < 0 || inc > maxScoreIncrement {
		log.Warn("ignoring implausible power stone increment",
			"target_character_id", req.GetCharacterId(), "increment", inc)
		return proto.Marshal(&ds2pb.RequestRegisterPowerStoneDataResponse{})
	}

	total, err := s.store.AddPowerStoneScore(context.Background(),
		cs.playerID, req.GetCharacterId(), inc, req.GetData())
	if err != nil {
		return nil, err
	}

	log.Info("power stone score registered",
		"target_character_id", req.GetCharacterId(),
		"increment", inc, "total", total, "data_bytes", len(req.GetData()))

	return proto.Marshal(&ds2pb.RequestRegisterPowerStoneDataResponse{})
}

// handleGetPowerStoneRanking answers a page of the leaderboard.
//
// The offset is 1-based, matching the reference's handling of the same field.
func (s *Service) handleGetPowerStoneRanking(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetPowerStoneRanking
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetPowerStoneRanking: %w", err)
	}

	count := req.GetCount()
	if count == 0 || count > maxRankingPage {
		count = maxRankingPage
	}

	rows, err := s.store.PowerStoneRankings(context.Background(), req.GetOffset(), count)
	if err != nil {
		return nil, err
	}

	datas := make([]*ds2pb.PowerStoneRankingData, 0, len(rows))
	for _, r := range rows {
		datas = append(datas, rankingToProto(r))
	}

	log.Info("power stone ranking page",
		"offset", req.GetOffset(),
		"requested", req.GetCount(), "returned", len(datas))

	return proto.Marshal(&ds2pb.RequestGetPowerStoneRankingResponse{Data: datas})
}

// handleGetPowerStoneMyRanking answers one character's own placement.
//
// `data` is `required` in the response, so a character with no entry still needs
// a fully-populated zero row rather than an omitted one — an unset required field
// produces a message the client's proto2 parser rejects outright, which surfaces
// as a hang rather than an empty board.
func (s *Service) handleGetPowerStoneMyRanking(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetPowerStoneMyRanking
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetPowerStoneMyRanking: %w", err)
	}

	// Keyed by the caller's player id as well as the character: character_id is
	// the client's local slot number, so every player has a character 1.
	r, found, err := s.store.PowerStoneRankingFor(context.Background(),
		cs.playerID, req.GetCharacterId())
	if err != nil {
		return nil, err
	}

	var data *ds2pb.PowerStoneRankingData
	if found {
		data = rankingToProto(r)
	} else {
		// The placeholder blob is ZERO-FILLED TO FULL LENGTH, not empty.
		//
		// The client's my-ranking result handler copies a FIXED 50 bytes out of
		// this field with no length check (v1.10 0x319CE8-0x319D24). Handing it
		// an empty byte string means it reads 50 bytes past the end of a
		// zero-length buffer — an out-of-bounds read on every not-found reply,
		// which is a plausible cause of the RPCS3 access violation seen while a
		// player was browsing this very screen.
		//
		// A real record carries 56 bytes, so that is what we send: the same
		// shape, all zeroes. Costs nothing and removes the hazard whether or not
		// it was the crash.
		data = &ds2pb.PowerStoneRankingData{
			PlayerId:    proto.Uint32(cs.playerID),
			CharacterId: proto.Uint32(req.GetCharacterId()),
			SerialRank:  proto.Uint32(0),
			Rank:        proto.Uint32(0),
			Score:       proto.Uint32(0),
			Data:        make([]byte, powerStoneBlobLen),
		}
	}

	log.Info("power stone my ranking",
		"target_character_id", req.GetCharacterId(),
		"found", found, "rank", data.GetRank(), "score", data.GetScore())

	return proto.Marshal(&ds2pb.RequestGetPowerStoneMyRankingResponse{Data: data})
}

// handleGetPowerStoneRankingRecordCount answers the board size, for paging.
func (s *Service) handleGetPowerStoneRankingRecordCount(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetPowerStoneRankingRecordCount
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetPowerStoneRankingRecordCount: %w", err)
	}

	n, err := s.store.PowerStoneRankingCount(context.Background())
	if err != nil {
		return nil, err
	}
	log.Info("power stone record count", "count", n)

	return proto.Marshal(&ds2pb.RequestGetPowerStoneRankingRecordCountResponse{
		Count: proto.Uint32(n),
	})
}
