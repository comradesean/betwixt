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

// Characterization of the dispatch table: what every opcode does today, pinned
// before the table is restructured.
//
// Routing is owned by two structures that must be edited together — the switch
// in boot.go and the handledOpcodes silence map — and the tri-state outcome
// (reply / deliberate silence / unhandled) is spread across the switch
// default, the map, and drain's nil checks. The golden map below is the
// before-picture: a later restructure that merges the two structures into one
// registry has to reproduce it opcode for opcode, or these tests fail.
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

	// inSilenceMap records handledOpcodes membership separately from kind.
	// The empty-payload error masks it: 13 of the 15 silence-map members
	// reject an empty payload before returning nil, so kind alone would show
	// them as errors and never reveal the set. Phase 1 folds the map into the
	// registry's silent flag; pinning membership per opcode is what proves the
	// fold preserved it.
	inSilenceMap bool
}

const (
	outcomeReply     = "reply"     // dispatch returned a payload; drain sends it
	outcomeSilent    = "silent"    // dispatch returned nil and handledOpcodes claims the opcode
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
// pins the routing fact that matters here — the case was reached, and the
// default branch cannot produce one — while what the handler would answer a
// real payload stays unpinned on purpose; the existing game tests own that.
// The 8 opcodes whose messages carry no required fields show their true
// outcome. Nothing classifies as unhandled: every routed opcode answers, is
// silent, or errors, and no handler returns nil without its opcode being in
// handledOpcodes.
var goldenDispatchRouting = map[uint32]dispatchOutcome{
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
	// return nil, nil. (The other thirteen handledOpcodes members error on
	// the empty payload and are marked inSilenceMap below.)
	opRequestNotifyRingBell:  {kind: outcomeSilent, inSilenceMap: true},
	opRequestNotifyKillEnemy: {kind: outcomeSilent, inSilenceMap: true},

	// The other 58 opcodes error on an empty payload — a proto2 required
	// field is unset — which proves the case was reached but masks
	// everything past unmarshalling. inSilenceMap marks the thirteen
	// silence-map members whose membership the error would otherwise hide.
	opRequestSendMessageToPlayers:       {kind: outcomeError},
	opRequestWaitForUserLogin:           {kind: outcomeError},
	opRequestCreateBloodstain:           {kind: outcomeError, inSilenceMap: true},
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
	opRequestUpdatePlayerCharacter:      {kind: outcomeError, inSilenceMap: true},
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
	opRequestUpdatePlayerStatus:         {kind: outcomeError, inSilenceMap: true},
	opRequestGetBreakInTargetList:       {kind: outcomeError},
	opRequestBreakInTarget:              {kind: outcomeError},
	opRequestRejectBreakInTarget:        {kind: outcomeError},
	opRequestGetVisitorList:             {kind: outcomeError},
	opRequestVisit:                      {kind: outcomeError},
	opRequestRejectVisit:                {kind: outcomeError},
	opRequestNotifyMirrorKnight:         {kind: outcomeError, inSilenceMap: true},
	opRequestRegisterQuickMatch:         {kind: outcomeError},
	opRequestUnregisterQuickMatch:       {kind: outcomeError},
	opRequestUpdateQuickMatch:           {kind: outcomeError},
	opRequestSearchQuickMatch:           {kind: outcomeError},
	opRequestJoinQuickMatch:             {kind: outcomeError},
	opRequestRejectQuickMatch:           {kind: outcomeError},
	opRequestNotifyJoinGuestPlayer:      {kind: outcomeError, inSilenceMap: true},
	opRequestNotifyLeaveGuestPlayer:     {kind: outcomeError, inSilenceMap: true},
	opRequestNotifyJoinSession:          {kind: outcomeError, inSilenceMap: true},
	opRequestNotifyLeaveSession:         {kind: outcomeError, inSilenceMap: true},
	opRequestGetAnnounceMessageList:     {kind: outcomeError},
	opRequestNotifyKillPlayer:           {kind: outcomeError, inSilenceMap: true},
	opRequestNotifyDeath:                {kind: outcomeError, inSilenceMap: true},
	opRequestNotifyOfflineDeathCount:    {kind: outcomeError, inSilenceMap: true},
	opRequestRegisterPowerStoneData:     {kind: outcomeError},
	opRequestGetPowerStoneRanking:       {kind: outcomeError},
	opRequestGetPowerStoneMyRanking:     {kind: outcomeError},
	opRequestNotifyBuyItem:              {kind: outcomeError, inSilenceMap: true},
	opRequestNotifyDisconnectSession:    {kind: outcomeError, inSilenceMap: true},
	opRequestGetRightMatchingArea:       {kind: outcomeError},
}

// TestDispatchRoutingCharacterization walks every opcode the package routes and
// compares the outcome against the golden map in both directions: an opcode
// that lost its route, gained one, or changed its answer all fail here.
func TestDispatchRoutingCharacterization(t *testing.T) {
	// The enumeration is the same source reader opcodes_test.go uses: every
	// case label in dispatch, resolved to its constant's value. The package
	// declares 68 op* constants and routes 66 of them. The two it does not
	// route — opPushManagementText (0x0389) and opPushRegulationFileUpdate
	// (0x038B) — are server-to-client PushMessageId values carried on outgoing
	// pushes, not incoming request opcodes, and are correctly absent from
	// dispatch. So the walk covers every opcode the package routes, but not
	// every constant it declares; whoever rewires this in Phase 1 must not read
	// the golden map as full declaration coverage.
	routed := dispatchedOpcodes(t)

	names := make(map[uint32]string, len(routed))
	for name, op := range routed {
		names[op] = name
	}

	got := make(map[uint32]dispatchOutcome, len(routed))
	for _, op := range routed {
		got[op] = walkDispatch(t, op)
	}
	// Two case labels resolving to the same value would silently collapse a
	// map entry; the golden map is keyed by value, so it must not lose any.
	if len(got) != len(routed) {
		t.Fatalf("%d dispatch cases resolved to %d distinct opcode values; entries "+
			"would be lost from the comparison", len(routed), len(got))
	}

	for op, want := range goldenDispatchRouting {
		actual, ok := got[op]
		if !ok {
			t.Errorf("%#04x (%s) is in the golden map but nothing dispatches it "+
				"anymore", op, opcodeName(names, op))
			continue
		}
		if actual != want {
			t.Errorf("%#04x (%s) routing changed: golden=%+v actual=%+v",
				op, opcodeName(names, op), want, actual)
		}
	}
	for op, actual := range got {
		if _, ok := goldenDispatchRouting[op]; !ok {
			t.Errorf("%#04x (%s) routes to %+v but is absent from the golden map; "+
				"if the routing is intended, record it there", op, opcodeName(names, op), actual)
		}
	}
}

// opcodeName resolves an opcode to its constant's name for a diagnostic. The
// names map is built from the routed set, so an opcode that lost its route —
// exactly the case the dropped-route report covers — has no entry there; print
// a marker instead of empty parens.
func opcodeName(names map[uint32]string, op uint32) string {
	if name, ok := names[op]; ok {
		return name
	}
	return "unrouted or unnamed"
}

// TestHandledOpcodesAreAllDispatched pins the sync hazard between the two
// structures that share ownership of "answered with silence": every key of
// handledOpcodes must also appear as a case in dispatch.
//
// The hazard is quiet in exactly the direction that matters. An opcode in the
// map but not in the switch is dispatched to the default branch, and
// handleMessage then reports it handled purely because of the map — so the
// message vanishes with no handler run and not even the "no handler, not
// replying" capture log that an unimplemented opcode produces. Adding a
// deliberately-silent opcode means editing both structures; this test is what
// fails when only one of them is edited. When the two structures are merged
// into a single registry the hazard disappears with them, and this test goes
// too.
func TestHandledOpcodesAreAllDispatched(t *testing.T) {
	routed := map[uint32]bool{}
	for _, op := range dispatchedOpcodes(t) {
		routed[op] = true
	}
	for op := range handledOpcodes {
		if !routed[op] {
			t.Errorf("%#04x is listed in handledOpcodes but has no case in "+
				"dispatch; the map would mark it handled while no handler runs, "+
				"and the message would be dropped without a log line", op)
		}
	}
}

// walkDispatch runs dispatch for one opcode against a pristine service and
// classifies the outcome.
//
// Everything is rebuilt per opcode — store, service, session — because several
// handlers write (bloodstains, quick-match registrations, world counters) and
// a write from one opcode's walk must not be able to color another's outcome;
// map iteration order would otherwise make the walk nondeterministic. The
// session's send function discards, so a handler that pushes on an empty
// payload writes into a void instead of dereferencing a nil conn.
//
// Classification mirrors handleMessage: error first, then reply, then the
// silence map, then unhandled. (An opcode that is both in handledOpcodes and
// answered by its handler would classify as reply — handleMessage would send
// that reply too, so the pin matches the wire behavior either way.)
func walkDispatch(t *testing.T, op uint32) dispatchOutcome {
	t.Helper()

	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open store for %#04x: %v", op, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(config.Default(), log, authtoken.NewRegistry(), st)

	sess := rudp.NewServerSession(func(reliable []byte, connectionPrefix bool) error {
		return nil
	})
	cs := &clientSession{
		done: make(chan struct{}),
		sess: sess,
		conn: rudp.NewMessageConn(sess),
	}
	t.Cleanup(cs.close)

	reply, err := svc.dispatch(log, cs, op, nil)
	outcome := dispatchOutcome{inSilenceMap: handledOpcodes[op]}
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
			t.Errorf("%#04x replied with bytes that are not valid protobuf wire "+
				"format: %v", op, err)
		}
		outcome.kind = outcomeReply
		outcome.replyLen = len(reply)
	case handledOpcodes[op]:
		outcome.kind = outcomeSilent
	default:
		outcome.kind = outcomeUnhandled
	}
	return outcome
}
