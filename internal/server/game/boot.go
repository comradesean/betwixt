package game

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2pb"
)

// Game-service message opcodes.
//
// CONFIRMED ON PS3: RequestWaitForUserLogin (0x0386) was observed from a real
// BLUS41045 client on 2026-08-05 as the first message after the reliable-UDP
// session established, carrying exactly the expected protobuf. That is the first
// evidence that PS3 shares the PC/SOTFS opcode numbering; the rest of the table in
// docs/protocol-map.md is still reference-derived and unverified.
const (
	opRequestWaitForUserLogin       Opcode = 0x0386
	opRequestGetAnnounceMessageList Opcode = 0x03EC
)

// handleMessage dispatches one decoded game message through the opcode registry.
//
// It returns the reply payload (nil for messages that take no reply), whether the
// opcode was handled at all, and any error. The handled flag matters for
// diagnosis: several opcodes are deliberately answered with silence because the
// client registers no response callback for them, and without this they would be
// logged identically to opcodes we simply have not implemented — which is exactly
// the signal used to find the next thing to build.
//
// Genuinely unhandled messages are logged with their payload rather than
// answered: the client tolerates silence better than a malformed reply, and the
// capture is what the remaining handlers get built from.
//
// The lookup and the tri-state classification live in one function because the
// classification needs the route it looked up. It was first shaped as a
// dispatch middleman over the registry, which forced a second s.routes read here
// just to consult silent and made the unregistered branch depend on the zero
// value of a missed map read. One lookup, no zero-value reasoning.
func (s *Service) handleMessage(log *slog.Logger, cs *clientSession, msgType Opcode, payload []byte) ([]byte, bool, error) {
	r, ok := s.routes[msgType]
	if !ok {
		return nil, false, nil
	}
	reply, err := r.handle(log, cs, payload)
	if err != nil {
		return nil, true, err
	}
	if reply == nil && !r.silent {
		return nil, false, nil
	}
	return reply, true, nil
}

// route is one opcode's routing decision: the handler that answers it, and
// whether the answer is deliberately silence.
//
// The type folds together the two structures that used to own routing — the
// switch in dispatch and the handledOpcodes silence map — which had to be
// edited in lockstep: adding a deliberately-silent opcode meant touching both,
// and a test existed only to catch edits that touched one. silent absorbed
// that map. One registry entry now carries the whole decision.
type route struct {
	// handle answers the opcode: payload in, reply-or-error out, the same
	// shape every dispatch case had.
	handle func(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error)

	// silent marks opcodes we deliberately answer with no reply, so they are
	// not mistaken for unimplemented ones. (Formerly the handledOpcodes map.)
	silent bool
}

// newRoutes builds the opcode registry: every opcode the server routes, in the
// order the dispatch switch used to list them. Handler bodies stay in their own
// files, where the per-opcode capture evidence lives; only the routing moves
// here. Adding an opcode is one entry here plus its handler — there is no
// second structure to remember.
//
// Built once in New and never mutated after: drain reads the registry under
// s.mu on every message, and concurrent reads of a fully-built map are safe
// while mutation after construction would not be.
func newRoutes(s *Service) map[Opcode]route {
	return map[Opcode]route{
		opRequestWaitForUserLogin:           {handle: s.handleWaitForUserLogin},
		opRequestGetAnnounceMessageList:     {handle: s.handleGetAnnounceMessageList},
		opRequestUpdateLoginPlayerCharacter: {handle: s.handleUpdateLoginPlayerCharacter},

		opRequestCreateBloodMessage:        {handle: s.handleCreateBloodMessage},
		opRequestGetBloodMessageList:       {handle: s.handleGetBloodMessageList},
		opRequestReentryBloodMessage:       {handle: s.handleReentryBloodMessage},
		opRequestRemoveBloodMessage:        {handle: s.handleRemoveBloodMessage},
		opRequestEvaluateBloodMessage:      {handle: s.handleEvaluateBloodMessage},
		opRequestGetBloodMessageEvaluation: {handle: s.handleGetBloodMessageEvaluation},

		opRequestCreateBloodstain:  {handle: s.handleCreateBloodstain, silent: true},
		opRequestGetBloodstainList: {handle: s.handleGetBloodstainList},
		opRequestGetDeadingGhost:   {handle: s.handleGetDeadingGhost},

		opRequestCreateGhostData:  {handle: s.handleCreateGhostData},
		opRequestGetGhostDataList: {handle: s.handleGetGhostDataList},

		opRequestCreateSign:  {handle: s.handleCreateSign},
		opRequestUpdateSign:  {handle: s.handleUpdateSign},
		opRequestRemoveSign:  {handle: s.handleRemoveSign},
		opRequestGetSignList: {handle: s.handleGetSignList},
		opRequestSummonSign:  {handle: s.handleSummonSign},
		opRequestRejectSign:  {handle: s.handleRejectSign},

		opRequestCreateMirrorKnightSign:  {handle: s.handleCreateMirrorKnightSign},
		opRequestUpdateMirrorKnightSign:  {handle: s.handleUpdateMirrorKnightSign},
		opRequestRemoveMirrorKnightSign:  {handle: s.handleRemoveMirrorKnightSign},
		opRequestGetMirrorKnightSignList: {handle: s.handleGetMirrorKnightSignList},
		opRequestSummonMirrorKnightSign:  {handle: s.handleSummonMirrorKnightSign},
		opRequestRejectMirrorKnightSign:  {handle: s.handleRejectMirrorKnightSign},
		opRequestNotifyMirrorKnight:      {handle: s.handleNotifyMirrorKnight, silent: true},

		opRequestGetTotalDeathCount:      {handle: s.handleGetTotalDeathCount},
		opRequestNotifyDeath:             {handle: s.handleNotifyDeath, silent: true},
		opRequestNotifyOfflineDeathCount: {handle: s.handleNotifyOfflineDeathCount, silent: true},
		opRequestNotifyKillPlayer:        {handle: s.handleNotifyKillPlayer, silent: true},

		opRequestRegisterPowerStoneData:         {handle: s.handleRegisterPowerStoneData},
		opRequestGetPowerStoneRanking:           {handle: s.handleGetPowerStoneRanking},
		opRequestGetPowerStoneMyRanking:         {handle: s.handleGetPowerStoneMyRanking},
		opRequestGetPowerStoneRankingRecordCoun: {handle: s.handleGetPowerStoneRankingRecordCount},

		opRequestSendMessageToPlayers: {handle: s.handleSendMessageToPlayers},

		opRequestRegisterQuickMatch:   {handle: s.handleRegisterQuickMatch},
		opRequestUnregisterQuickMatch: {handle: s.handleUnregisterQuickMatch},
		opRequestUpdateQuickMatch:     {handle: s.handleUpdateQuickMatch},
		opRequestSearchQuickMatch:     {handle: s.handleSearchQuickMatch},
		opRequestJoinQuickMatch:       {handle: s.handleJoinQuickMatch},
		opRequestRejectQuickMatch:     {handle: s.handleRejectQuickMatch},

		opRequestGetRightMatchingArea: {handle: s.handleGetRightMatchingArea},

		opRequestGetVisitorList: {handle: s.handleGetVisitorList},
		opRequestVisit:          {handle: s.handleVisit},
		opRequestRejectVisit:    {handle: s.handleRejectVisit},

		opRequestGetBreakInTargetList: {handle: s.handleGetBreakInTargetList},
		opRequestBreakInTarget:        {handle: s.handleBreakInTarget},
		opRequestRejectBreakInTarget:  {handle: s.handleRejectBreakInTarget},

		opRequestGetLoginPlayerCharacter: {handle: s.handleGetLoginPlayerCharacter},
		opRequestGetPlayerCharacter:      {handle: s.handleGetPlayerCharacter},
		opRequestGetPlayerCharacterList:  {handle: s.handleGetPlayerCharacterList},

		opServerPing:                     {handle: s.handleServerPing},
		opRequestMeasureUploadBandwidth:  {handle: s.handleMeasureUploadBandwidth},
		opRequestMeasureDownloadBandwith: {handle: s.handleMeasureDownloadBandwidth},
		opRequestBenchmarkThroughput:     {handle: s.handleBenchmarkThroughput},

		opRequestNotifyJoinSession:       {handle: s.handleNotifyJoinSession, silent: true},
		opRequestNotifyLeaveSession:      {handle: s.handleNotifyLeaveSession, silent: true},
		opRequestNotifyJoinGuestPlayer:   {handle: s.handleNotifyJoinGuestPlayer, silent: true},
		opRequestNotifyLeaveGuestPlayer:  {handle: s.handleNotifyLeaveGuestPlayer, silent: true},
		opRequestNotifyRingBell:          {handle: s.handleNotifyRingBell, silent: true},
		opRequestNotifyKillEnemy:         {handle: s.handleNotifyKillEnemy, silent: true},
		opRequestNotifyBuyItem:           {handle: s.handleNotifyBuyItem, silent: true},
		opRequestNotifyDisconnectSession: {handle: s.handleNotifyDisconnectSession, silent: true},

		opRequestUpdatePlayerStatus:    {handle: s.handleUpdatePlayerStatus, silent: true},
		opRequestUpdatePlayerCharacter: {handle: s.handleUpdatePlayerCharacter, silent: true},
	}
}

// handleGetAnnounceMessageList answers the client's request for server
// announcements — the "Retrieving information" step, which blocks boot until it
// gets a reply.
//
// Both lists are returned present but empty. `changes` and `notices` are both
// `required`, so omitting either produces a message the client's proto2 parser
// rejects outright; an empty list is not the same as an absent one here.
//
// This is also the channel the reference uses to deliver bans and warnings, by
// returning an announcement and then disconnecting. Nothing needs that yet.
func (s *Service) handleGetAnnounceMessageList(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestGetAnnounceMessageList
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestGetAnnounceMessageList: %w", err)
	}
	log.Info("announce message list requested",
		"max_entries", req.GetMaxEntries())

	resp := &ds2pb.RequestGetAnnounceMessageListResponse{
		Changes: &ds2pb.AnnounceMessageDataList{},
		Notices: &ds2pb.AnnounceMessageDataList{},
	}
	return proto.Marshal(resp)
}

// handleWaitForUserLogin answers the first message of the game session and
// assigns the player id everything downstream is keyed by.
func (s *Service) handleWaitForUserLogin(log *slog.Logger, cs *clientSession, payload []byte) ([]byte, error) {
	var req ds2pb.RequestWaitForUserLogin
	if err := proto.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("parse RequestWaitForUserLogin: %w", err)
	}

	// FromSoftware named this field steam_id in the PC protos; we have renamed it
	// psn_id since this server targets PS3, where it carries the PSN online ID.
	// The wire format is unchanged - only the name.
	accountID := req.GetPsnId()
	if accountID == "" {
		return nil, fmt.Errorf("RequestWaitForUserLogin has an empty account id")
	}

	// Persisted and stable: the same PSN account always gets the same player id
	// (setIdentity documents why that matters).
	playerID, err := s.store.PlayerID(context.Background(), accountID)
	if err != nil {
		return nil, err
	}
	cs.setIdentity(accountID, playerID)

	// The session has an identity now: bind it so the login line below and the
	// pushes it triggers carry player_id and psn_id from the logger.
	log = cs.boundLog()

	log.Info("player logged in to game service",
		"unknown_1", req.GetUnknown_1(), "unknown_2", req.GetUnknown_2(),
		"unknown_3", req.GetUnknown_3(), "unknown_4", req.GetUnknown_4())

	// Push the configured server text once the client has an identity. This is
	// queued behind the login reply rather than sent instead of it — the client
	// will not proceed while a request/response is outstanding.
	s.sendManagementText(log, cs)

	// The resource pushes go through the same guarded helper the boundary
	// re-push uses (review B2): a re-push can never overlap this run, and the
	// run records the schedule key its state matches, so the sweep knows what
	// this session's client is known to be receiving.
	pushKey, keyErr := s.currentScheduleKey()
	if keyErr != nil {
		// Config.Validate rules an unparseable anchor out at load; only a
		// hand-assembled Config reaches here. Push anyway — the client needs
		// its state — but with no key recorded, so the boundary sweep leaves
		// this session alone until its next login.
		log.Warn("login push: schedule key unavailable, pushing without one",
			"err", keyErr)
	}
	s.pushResourceRun(log, cs, pushKey)

	resp := &ds2pb.RequestWaitForUserLoginResponse{
		PsnId:    proto.String(accountID),
		PlayerId: proto.Uint32(cs.playerID),
	}
	return proto.Marshal(resp)
}
