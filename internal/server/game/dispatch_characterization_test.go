package game

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/frpg/rudp"
	"github.com/sstreight/dso/internal/server/authtoken"
	"github.com/sstreight/dso/internal/server/store"
)

// Characterization of the dispatch table: what every opcode does, pinned before
// the table was restructured (Phase 0) and kept as the proof that the Phase 1
// registry fold preserved it.
//
// Routing used to be owned by two structures that had to be edited together —
// the switch in boot.go and the handledOpcodes silence map — and the tri-state
// outcome (reply / deliberate silence / unhandled) was spread across the switch
// default, the map, and drain's nil checks. Phase 1 merged both into the opcode
// registry (boot.go's newRoutes): one entry per opcode, its handler, and
// whether silence is the deliberate answer. The golden map below is the
// before-picture and the after-proof at once — the registry has to reproduce it
// opcode for opcode, or these tests fail. The sync-invariant test that guarded
// the two structures' overlap (TestHandledOpcodesAreAllDispatched) went with
// the merge, as its own comment predicted: the hazard cannot exist in one
// structure.
//
// Only routing is pinned, never handler internals. The walk feeds every opcode
// an empty payload and records the shape of the answer; what the handlers do
// with real payloads is already pinned by the existing game tests.

// dispatchOutcome is what dispatch produced for one opcode.
//
// The first three kinds are the tri-state drain acts on. The fourth, error,
// exists because empty payloads do not reach handler logic at all: most
// request messages are proto2 with required fields, and proto.Unmarshal of an
// empty payload fails on the first required field (RequiredNotSet), which the
// handlers surface as an error. An error is still a routing fact — the default branch
// cannot produce one, so an error proves the case was reached — but the error
// text is deliberately not pinned: that would be handler behavior, not
// routing.
type dispatchOutcome struct {
	kind     string
	replyLen int // length of the reply payload; only meaningful for outcomeReply

	// silent records the registry's silent flag separately from kind.
	// The empty-payload error masks it: 13 of the 15 silent members reject an
	// empty payload before returning nil, so kind alone would show them as
	// errors and never reveal the set. The flag absorbed the handledOpcodes
	// map in Phase 1; pinning membership per opcode is what proves the fold
	// preserved it.
	silent bool
}

const (
	outcomeReply     = "reply"     // dispatch returned a payload; drain sends it
	outcomeSilent    = "silent"    // nil reply and the registry's silent flag claims the opcode
	outcomeUnhandled = "unhandled" // dispatch returned nil and nothing claims the opcode
	outcomeError     = "error"     // dispatch returned an error
)

// goldenDispatchRouting is the routing table as observed on 2026-12-19, keyed
// by opcode constant. Keying by the constant (rather than a literal value)
// means a corrected opcode value moves the entry with it; pinning the values
// themselves against the client binary is TestDispatchedOpcodesAreInThePS3Map's
// job, not this map's.
//
// The shape is dominated by empty payloads: 58 of the 66 request messages are
// proto2 with required fields, so an empty payload fails proto.Unmarshal
// before any handler logic runs and the outcome is error. The error still
// pins the routing fact that matters here — the route was reached, and an
// unregistered opcode cannot produce one — while what the handler would answer
// a real payload stays unpinned on purpose; the existing game tests own that.
// The 8 opcodes whose messages carry no required fields show their true
// outcome. Nothing classifies as unhandled: every routed opcode answers, is
// silent, or errors, and no handler returns nil without its route being marked
// silent.
var goldenDispatchRouting = map[Opcode]dispatchOutcome{
	// Six opcodes answer an empty payload. The four probes reply with a
	// zero-length buffer — their request messages are empty, and
	// proto.Marshal of an empty message is non-nil but zero bytes, which
	// drain sends. The two counters read world state from a fresh store and
	// reply with 2 bytes (a zero-valued field).
	opServerPing:                            {kind: outcomeReply},
	opRequestMeasureUploadBandwidth:         {kind: outcomeReply},
	opRequestMeasureDownloadBandwith:        {kind: outcomeReply},
	opRequestBenchmarkThroughput:            {kind: outcomeReply},
	opRequestGetTotalDeathCount:             {kind: outcomeReply, replyLen: 2},
	opRequestGetPowerStoneRankingRecordCoun: {kind: outcomeReply, replyLen: 2},

	// Two opcodes are deliberately silent on an empty payload: the notify
	// handlers whose messages carry no required fields and whose handlers
	// return nil, nil. (The other thirteen silent members error on the empty
	// payload and are marked silent below.)
	opRequestNotifyRingBell:  {kind: outcomeSilent, silent: true},
	opRequestNotifyKillEnemy: {kind: outcomeSilent, silent: true},

	// The other 58 opcodes error on an empty payload — a proto2 required
	// field is unset — which proves the route was reached but masks
	// everything past unmarshalling. silent marks the thirteen silent members
	// whose membership the error would otherwise hide.
	opRequestSendMessageToPlayers:       {kind: outcomeError},
	opRequestWaitForUserLogin:           {kind: outcomeError},
	opRequestCreateBloodstain:           {kind: outcomeError, silent: true},
	opRequestGetBloodstainList:          {kind: outcomeError},
	opRequestGetDeadingGhost:            {kind: outcomeError},
	opRequestCreateSign:                 {kind: outcomeError},
	opRequestUpdateSign:                 {kind: outcomeError},
	opRequestRemoveSign:                 {kind: outcomeError},
	opRequestGetSignList:                {kind: outcomeError},
	opRequestSummonSign:                 {kind: outcomeError},
	opRequestRejectSign:                 {kind: outcomeError},
	opRequestCreateMirrorKnightSign:     {kind: outcomeError},
	opRequestUpdateMirrorKnightSign:     {kind: outcomeError},
	opRequestRemoveMirrorKnightSign:     {kind: outcomeError},
	opRequestGetMirrorKnightSignList:    {kind: outcomeError},
	opRequestSummonMirrorKnightSign:     {kind: outcomeError},
	opRequestRejectMirrorKnightSign:     {kind: outcomeError},
	opRequestUpdatePlayerCharacter:      {kind: outcomeError, silent: true},
	opRequestGetPlayerCharacter:         {kind: outcomeError},
	opRequestCreateBloodMessage:         {kind: outcomeError},
	opRequestRemoveBloodMessage:         {kind: outcomeError},
	opRequestReentryBloodMessage:        {kind: outcomeError},
	opRequestGetBloodMessageList:        {kind: outcomeError},
	opRequestEvaluateBloodMessage:       {kind: outcomeError},
	opRequestGetBloodMessageEvaluation:  {kind: outcomeError},
	opRequestCreateGhostData:            {kind: outcomeError},
	opRequestGetGhostDataList:           {kind: outcomeError},
	opRequestGetLoginPlayerCharacter:    {kind: outcomeError},
	opRequestGetPlayerCharacterList:     {kind: outcomeError},
	opRequestUpdateLoginPlayerCharacter: {kind: outcomeError},
	opRequestUpdatePlayerStatus:         {kind: outcomeError, silent: true},
	opRequestGetBreakInTargetList:       {kind: outcomeError},
	opRequestBreakInTarget:              {kind: outcomeError},
	opRequestRejectBreakInTarget:        {kind: outcomeError},
	opRequestGetVisitorList:             {kind: outcomeError},
	opRequestVisit:                      {kind: outcomeError},
	opRequestRejectVisit:                {kind: outcomeError},
	opRequestNotifyMirrorKnight:         {kind: outcomeError, silent: true},
	opRequestRegisterQuickMatch:         {kind: outcomeError},
	opRequestUnregisterQuickMatch:       {kind: outcomeError},
	opRequestUpdateQuickMatch:           {kind: outcomeError},
	opRequestSearchQuickMatch:           {kind: outcomeError},
	opRequestJoinQuickMatch:             {kind: outcomeError},
	opRequestRejectQuickMatch:           {kind: outcomeError},
	opRequestNotifyJoinGuestPlayer:      {kind: outcomeError, silent: true},
	opRequestNotifyLeaveGuestPlayer:     {kind: outcomeError, silent: true},
	opRequestNotifyJoinSession:          {kind: outcomeError, silent: true},
	opRequestNotifyLeaveSession:         {kind: outcomeError, silent: true},
	opRequestGetAnnounceMessageList:     {kind: outcomeError},
	opRequestNotifyKillPlayer:           {kind: outcomeError, silent: true},
	opRequestNotifyDeath:                {kind: outcomeError, silent: true},
	opRequestNotifyOfflineDeathCount:    {kind: outcomeError, silent: true},
	opRequestRegisterPowerStoneData:     {kind: outcomeError},
	opRequestGetPowerStoneRanking:       {kind: outcomeError},
	opRequestGetPowerStoneMyRanking:     {kind: outcomeError},
	opRequestNotifyBuyItem:              {kind: outcomeError, silent: true},
	opRequestNotifyDisconnectSession:    {kind: outcomeError, silent: true},
	opRequestGetRightMatchingArea:       {kind: outcomeError},
}

// TestDispatchRoutingCharacterization walks every opcode the registry routes and
// compares the outcome against the golden map in both directions: an opcode
// that lost its route, gained one, or changed its answer all fail here.
func TestDispatchRoutingCharacterization(t *testing.T) {
	// The enumeration is the registry itself, through opcodes_test.go's
	// dispatchedOpcodes. The package declares 68 op* constants and routes 66
	// of them. The two it does not route — opPushManagementText (0x0389) and
	// opPushRegulationFileUpdate (0x038B) — are server-to-client PushMessageId
	// values carried on outgoing pushes, not incoming request opcodes, and are
	// correctly absent from the registry. So the walk covers every opcode the
	// package routes, but not every constant it declares; the golden map must
	// not be read as full declaration coverage.
	//
	// The walk used to also check that two case labels resolving to the same
	// value could not collapse a map entry; registry keys are distinct by
	// construction, so that hazard died with the source parser.
	routed := dispatchedOpcodes(t)

	got := make(map[Opcode]dispatchOutcome, len(routed))
	for op := range routed {
		got[op] = walkDispatch(t, op)
	}

	for op, want := range goldenDispatchRouting {
		actual, ok := got[op]
		if !ok {
			t.Errorf("%s is in the golden map but nothing routes it anymore", op)
			continue
		}
		if actual != want {
			t.Errorf("%s routing changed: golden=%+v actual=%+v", op, want, actual)
		}
	}
	for op, actual := range got {
		if _, ok := goldenDispatchRouting[op]; !ok {
			t.Errorf("%s routes to %+v but is absent from the golden map; "+
				"if the routing is intended, record it there", op, actual)
		}
	}
}

// TestUnhandledOpcodeStaysUnhandled pins the third state of handleMessage's
// tri-state. The golden walk only covers routed opcodes, and every routed opcode
// answers, is silent, or errors — so nothing else pinned the unregistered branch:
// a handleMessage refactor that flipped handled=true for nil-reply, non-silent
// opcodes would have passed every other test in the package. This probe walks an
// opcode the registry must never route — opPushManagementText, a server-to-client
// PushMessageId value (tasks/dispatch-characterization.md oddity 8) — through the
// same handleMessage entry point drain uses, and requires the capture-signal
// outcome: no reply, not handled. That is the (nil, false, nil) return the "no
// handler, not replying" log in drain keys off; losing it would silence the
// signal the next handlers get built from.
func TestUnhandledOpcodeStaysUnhandled(t *testing.T) {
	outcome := walkDispatch(t, opPushManagementText)
	if outcome.kind != outcomeUnhandled || outcome.silent {
		t.Errorf("%#04x is unrouted but handleMessage classified it %+v; want "+
			"{kind:%s} with no silence claim", opPushManagementText, outcome,
			outcomeUnhandled)
	}
}

// walkDispatch runs one opcode through handleMessage — the same entry point
// drain uses — against a pristine service and classifies the outcome.
//
// Everything is rebuilt per opcode — store, service, session — because several
// handlers write (bloodstains, quick-match registrations, world counters) and
// a write from one opcode's walk must not be able to color another's outcome;
// map iteration order would otherwise make the walk nondeterministic. The
// session's send function discards, so a handler that pushes on an empty
// payload writes into a void instead of dereferencing a nil conn.
//
// The walk calls handleMessage — not the dispatch middleman Phase 0 called
// directly — and classifies by the tri-state it returns: error first, then
// reply, then handled-but-silent, then unhandled. Mirroring the classification
// order here by hand, as Phase 0 did, left handleMessage's own logic unpinned —
// a refactor that changed the tri-state without changing routing would have
// passed. Calling it is what the Phase 0 review note asked Phase 1 to do; Phase
// 5 then inlined the dispatch middleman into handleMessage, and the walk never
// noticed — the point of pinning the entry point drain actually uses. (An
// opcode that is both silent and answered by its handler still classifies as
// reply — handleMessage would send that reply too, so the pin matches the wire
// behavior either way.)
func walkDispatch(t *testing.T, op Opcode) dispatchOutcome {
	t.Helper()

	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open store for %s: %v", op, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(config.Default(), log, authtoken.NewRegistry(), st)

	sess := rudp.NewServerSession(func(reliable []byte, connectionPrefix bool) error {
		return nil
	})
	cs := &clientSession{
		log:  log,
		done: make(chan struct{}),
		sess: sess,
		conn: rudp.NewMessageConn(sess),
	}
	t.Cleanup(cs.close)

	reply, handled, err := svc.handleMessage(log, cs, op, nil)
	outcome := dispatchOutcome{silent: svc.routes[op].silent}
	switch {
	case err != nil:
		outcome.kind = outcomeError
	case reply != nil:
		// The reply must be well-formed protobuf wire format: drain hands it
		// straight to SendReply. Unmarshalling into Empty accepts any valid
		// encoding (every field lands in unknown fields) and rejects corrupt
		// bytes, so this pins "marshalable" without naming a response type.
		var sink emptypb.Empty
		if err := proto.Unmarshal(reply, &sink); err != nil {
			t.Errorf("%s replied with bytes that are not valid protobuf wire "+
				"format: %v", op, err)
		}
		outcome.kind = outcomeReply
		outcome.replyLen = len(reply)
	case handled:
		outcome.kind = outcomeSilent
	default:
		outcome.kind = outcomeUnhandled
	}
	return outcome
}
