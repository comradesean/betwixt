package game

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2pb"
)

// CONFIRMED ON PS3 by live capture from a real BLUS41045 client, 2026-08-05.
const (
	opRequestUpdateLoginPlayerCharacter Opcode = 0x03B6
	opRequestUpdatePlayerStatus         Opcode = 0x03B8
	opRequestUpdatePlayerCharacter      Opcode = 0x03A8
)

// handleUpdateLoginPlayerCharacter assigns the character slot the client will
// play as. This is the "Initializing online mode..." step.
//
// The client sends character_id = 0 to mean "allocate one for me", along with the
// ids it already holds locally. The server picks the lowest positive id that neither the
// client nor the store already has. A non-zero id means the client is
// re-asserting a slot it already has, so it is echoed back unchanged.
//
// Consulting the store matters: the client only volunteers the slots it knows
// about, so allocating from that alone would hand out an id already recorded for
// this player on another console and silently merge two characters.
func (s *Service) handleUpdateLoginPlayerCharacter(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestUpdateLoginPlayerCharacter
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestUpdateLoginPlayerCharacter: %w", err)
	}

	characterID := req.GetCharacterId()
	if characterID == 0 {
		known, err := s.store.CharacterIDs(context.Background(), cs.playerID)
		if err != nil {
			return nil, err
		}
		characterID = lowestFreeCharacterID(append(known, req.GetLocalCharacterIds()...))
		// The dispatch logger was bound before this handler could assign the
		// slot, so it cannot carry character_id; record the slot first and log
		// through the session logger, which then binds it exactly once.
		cs.setCharacterID(characterID)
		cs.boundLog().Info("allocated character id",
			"local_character_ids", req.GetLocalCharacterIds())
	} else {
		cs.setCharacterID(characterID)
		cs.boundLog().Info("client asserted character id")
	}

	resp := &ds2pb.RequestUpdateLoginPlayerCharacterResponse{
		CharacterId: proto.Uint32(characterID),
	}
	return proto.Marshal(resp)
}

// lowestFreeCharacterID returns the smallest id >= 1 that is not in taken.
func lowestFreeCharacterID(taken []uint32) uint32 {
	inUse := make(map[uint32]bool, len(taken))
	for _, id := range taken {
		inUse[id] = true
	}
	for id := uint32(1); ; id++ {
		if !inUse[id] {
			return id
		}
	}
}

// handleUpdatePlayerStatus records the periodic status blob the client uploads.
//
// This is the heartbeat that drives every matchmaking filter: soul memory,
// current area and covenant all come from here. The blob is a
// DS2_Frpg2PlayerData.AllStatus protobuf — ordinary protobuf, never an opaque
// payload. It is also stored verbatim, because only a fraction of it is
// decoded.
//
// Returns no reply. Decompilation shows this opcode registers no response
// callback (docs/protocol-map-ps3.md), and a live client reached in-game with it
// unanswered — so the client genuinely does not wait on one. The PC reference
// sends an empty response, which is one of the places it differs from PS3.
func (s *Service) handleUpdatePlayerStatus(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestUpdatePlayerStatus
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestUpdatePlayerStatus: %w", err)
	}
	// Refresh the matching profile. Log at Info only when the visitor pool
	// changes: the blob arrives constantly, but entering or leaving a pool is
	// the event that decides whether auto-summons can find this player at all,
	// and it is the first thing to check when one "does nothing".
	prevPool := visitorPoolFor(cs.profile)
	prevArea := cs.profile.onlineActivityArea

	// Snapshot the diagnostic fields so the change can be reported as a delta.
	// Copied rather than aliased, since updateStatus mutates the map in place.
	prevFields := make(map[string]uint32, len(cs.profile.statusFields))
	for k, v := range cs.profile.statusFields {
		prevFields[k] = v
	}

	cs.updateStatus(req.GetStatus())

	// Report which status fields moved. This is the tool for finding gates not yet
	// modelled: stand somewhere the client refuses an invasion, step out,
	// and whichever field flips is the one to read. That is exactly how
	// online_activity_area_id was identified.
	//
	// Only fields that actually changed are printed, so a quiet client is quiet
	// in the log too.
	if changed := changedFields(prevFields, cs.profile.statusFields); len(changed) > 0 {
		log.Info("status fields changed",
			"changed", strings.Join(changed, " "))
	}

	// Log every activity-area change, not just pool changes. Walking into a zone
	// the server does not recognise produces no pool transition at all — None to None —
	// so without this an unknown covenant area is completely silent, and the
	// only symptom is a summon that never fires for no visible reason.
	//
	// This is how a missing cell constant gets discovered: enter the area, read
	// the id off this line, add it. The second Rat King zone is still unknown
	// and is expected to arrive this way.
	if area := cs.profile.onlineActivityArea; area != prevArea {
		log.Info("activity area changed",
			"from", prevArea, "to", area,
			"known_rat_cell", ratCells[area],
			"known_bell_keeper_cell", isBellKeeperCell(area),
			"covenant", cs.profile.effectiveCovenant())
	}

	if pool := visitorPoolFor(cs.profile); pool != prevPool {
		log.Info("visitor pool changed",
			"from", prevPool, "to", pool,
			// effectiveCovenant, not the field: covenant is a *uint32 so that
			// "no covenant" can be told from "not told yet", and logging the
			// field itself prints a pointer address.
			"covenant", cs.profile.effectiveCovenant(),
			"activity_area", cs.profile.onlineActivityArea,
			"soul_memory", cs.profile.soulMemory,
			"tier", soulMemoryTier(cs.profile.soulMemory),
			"at_bonfire", cs.profile.sittingAtBonfire)
	}

	if cs.characterID != 0 {
		if err := s.store.SaveCharacterStatus(context.Background(),
			cs.playerID, cs.characterID, req.GetStatus()); err != nil {
			return nil, err
		}
	}
	log.Debug("player status updated",
		"status_bytes", len(cs.status), "parsed", cs.profile.received)
	return nil, nil
}

// handleUpdatePlayerCharacter persists the opaque character save blob.
//
// Stored verbatim and never interpreted, as the reference does. Returns no reply
// for the same reason as handleUpdatePlayerStatus.
func (s *Service) handleUpdatePlayerCharacter(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestUpdatePlayerCharacter
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestUpdatePlayerCharacter: %w", err)
	}
	if err := s.store.SaveCharacterData(context.Background(),
		cs.playerID, req.GetCharacterId(), req.GetCharacterData()); err != nil {
		return nil, err
	}
	// target_character_id is the slot the request names; the bound logger
	// supplies the session's own slot as character_id.
	log.Debug("player character updated",
		"target_character_id", req.GetCharacterId(),
		"data_bytes", len(req.GetCharacterData()))
	return nil, nil
}

// opRequestGetLoginPlayerCharacter is request/response and was going unanswered.
const opRequestGetLoginPlayerCharacter Opcode = 0x03B3

// handleGetLoginPlayerCharacter returns a player's current character blob.
func (s *Service) handleGetLoginPlayerCharacter(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetLoginPlayerCharacter
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetLoginPlayerCharacter: %w", err)
	}
	targetID := uint32(req.GetPlayerId())
	characterID := cs.characterID
	data := []byte{}

	// The blob belongs to whichever player was asked about, which is not always
	// the caller — the client asks about others too.
	if c, ok, err := s.store.GetCharacter(context.Background(), targetID, characterID); err != nil {
		return nil, err
	} else if ok {
		data = c.Data
	}

	log.Debug("login player character requested",
		"for_player_id", targetID,
		"data_bytes", len(data))
	return proto.Marshal(&ds2pb.RequestGetLoginPlayerCharacterResponse{
		PlayerId:      proto.Int64(req.GetPlayerId()),
		CharacterId:   proto.Uint32(characterID),
		CharacterData: data,
	})
}

// Character reads. Both are request/response and were going unanswered.
const (
	opRequestGetPlayerCharacter     Opcode = 0x03A9
	opRequestGetPlayerCharacterList Opcode = 0x03B5
)

// handleGetPlayerCharacter returns one character's saved blob.
//
// All three response fields are `required`, so a character the store does not hold
// still gets a complete reply with an empty blob rather than silence — an
// unanswered request/response stalls whatever UI is waiting on it, and the client
// will not open other online UI while one is outstanding.
func (s *Service) handleGetPlayerCharacter(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetPlayerCharacter
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetPlayerCharacter: %w", err)
	}

	// character_id is the REQUESTER'S local slot number, and a client has no way
	// to learn anyone else's. So when it fetches another player's record — which
	// it does to render a summon sign's owner — it sends its own slot with their
	// player id, and that only matches by luck.
	//
	// Observed live 2026-08-06: a player using slot 4 asked for slot 4 of a
	// player whose only character is slot 3, and got nothing. The sign still
	// worked, but the client had been handed an empty record where a 404-byte
	// save blob belonged.
	//
	// So for a cross-player fetch the slot is meaningless and is ignored: look
	// the player up and return the character they actually have. Own-player
	// fetches keep using the slot, since there the client does know its own
	// slots and may legitimately be asking for a specific one.
	wantID := req.GetCharacterId()
	crossPlayer := req.GetPlayerId() != cs.playerID
	if crossPlayer {
		ids, err := s.store.CharacterIDs(context.Background(), req.GetPlayerId())
		if err != nil {
			return nil, err
		}
		if len(ids) > 0 {
			wantID = ids[0]
		}
	}

	data := []byte{}
	c, ok, err := s.store.GetCharacter(context.Background(), req.GetPlayerId(), wantID)
	if err != nil {
		return nil, err
	}
	if ok {
		data = c.Data
	}

	log.Info("player character requested",
		"by_player_id", cs.playerID, "for_player_id", req.GetPlayerId(),
		"asked_character_id", req.GetCharacterId(), "served_character_id", wantID,
		"cross_player", crossPlayer, "found", ok, "data_bytes", len(data))

	return proto.Marshal(&ds2pb.RequestGetPlayerCharacterResponse{
		PlayerId:      proto.Uint32(req.GetPlayerId()),
		CharacterId:   proto.Uint32(req.GetCharacterId()),
		CharacterData: data,
	})
}

// handleGetPlayerCharacterList answers the character-list request (0x03B5).
//
// The response has three required fields (player_id, character_id,
// character_data), so an empty message fails to marshal and the request would
// go unanswered; an unanswered request blocks other online UI. The reply echoes
// the request's player_id and character_id and carries the stored data for that
// character, or an empty blob when none is stored. The request also carries a
// character_data blob; what the client means by the request is unconfirmed by
// capture, so it is logged in full.
func (s *Service) handleGetPlayerCharacterList(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetPlayerCharacterList
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetPlayerCharacterList: %w", err)
	}

	data := []byte{}
	c, ok, err := s.store.GetCharacter(context.Background(), req.GetPlayerId(), req.GetCharacterId())
	if err != nil {
		return nil, err
	}
	if ok && c.Data != nil {
		data = c.Data
	}

	log.Info("player character list requested",
		"by_player_id", cs.playerID, "for_player_id", req.GetPlayerId(),
		"target_character_id", req.GetCharacterId(),
		"request_data_bytes", len(req.GetCharacterData()),
		"found", ok, "data_bytes", len(data))

	return proto.Marshal(&ds2pb.RequestGetPlayerCharacterListResponse{
		PlayerId:      proto.Uint32(req.GetPlayerId()),
		CharacterId:   proto.Uint32(req.GetCharacterId()),
		CharacterData: data,
	})
}
