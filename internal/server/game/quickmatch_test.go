package game

import (
	"log/slog"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/proto/ds2pb"
)

const (
	arenaArea int64 = 10230000
	arenaCell int64 = 102350
)

func registerArena(t *testing.T, svc *Service, log *slog.Logger, cs *clientSession, mode ds2pb.QuickMatchGameMode) {
	t.Helper()
	raw, err := proto.Marshal(&ds2pb.RequestRegisterQuickMatch{
		OnlineAreaId:      proto.Int64(arenaArea),
		CellId:            proto.Int64(arenaCell),
		MatchingParameter: testMatchingParameter(),
		Mode:              mode.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleRegisterQuickMatch(log, cs, raw); err != nil {
		t.Fatal(err)
	}
}

func searchArena(t *testing.T, svc *Service, log *slog.Logger, cs *clientSession, mode ds2pb.QuickMatchGameMode, cell int64) []*ds2pb.QuickMatchData {
	t.Helper()
	raw, err := proto.Marshal(&ds2pb.RequestSearchQuickMatch{
		OnlineAreaId:      proto.Int64(arenaArea),
		CellId:            proto.Int64(cell),
		MatchingParameter: testMatchingParameter(),
		MaxResults:        proto.Int64(10),
		Mode:              mode.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}
	replyRaw, err := svc.handleSearchQuickMatch(log, cs, raw)
	if err != nil {
		t.Fatal(err)
	}
	var resp ds2pb.RequestSearchQuickMatchResponse
	if err := proto.Unmarshal(replyRaw, &resp); err != nil {
		t.Fatalf("client-side parse would reject our reply: %v", err)
	}
	return resp.GetMatches()
}

// TestArenaSearchFindsRegisteredOpponent is the basic loop: one player advertises,
// another finds them.
func TestArenaSearchFindsRegisteredOpponent(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	found := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell)
	if len(found) != 1 {
		t.Fatalf("found %d matches, want 1", len(found))
	}
	if got := uint32(found[0].GetPlayerId()); got != host.playerID {
		t.Errorf("found player %d, want the host %d", got, host.playerID)
	}
	// The searcher must never be offered their own registration. Note the host
	// WILL now see the joiner: a search re-asserts the searcher's availability,
	// so the joiner became queued by looking.
	for _, m := range searchArena(t, svc, log, host,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell) {
		if uint32(m.GetPlayerId()) == host.playerID {
			t.Error("host was offered their own registration")
		}
	}
}

// TestArenaSearchFiltersByVenueNotByMap — the venue is area plus mode, and mixing
// venues would match players into the wrong arena entirely.
//
// The cell is deliberately NOT a filter. It selects the map (one of three statues
// per arena), and the documented behaviour is to pair across maps when nobody is
// queued at yours. An earlier version of this test asserted the opposite and was
// encoding a bug: two players at different statues could see each other and never
// meet.
func TestArenaSearchFiltersByVenueNotByMap(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	if got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Blue, arenaCell); len(got) != 0 {
		t.Errorf("Blue venue returned %d Brotherhood registrations", len(got))
	}
	if got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell+1); len(got) != 1 {
		t.Errorf("a different statue in the same arena returned %d opponents, want 1", len(got))
	}
}

// TestReregisteringReplaces — the client's own register/update cycle would
// otherwise accumulate duplicate advertisements for one player.
func TestReregisteringReplaces(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	if got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell); len(got) != 1 {
		t.Errorf("found %d registrations for one player, want 1", len(got))
	}
}

// TestArenaRegistrationDroppedOnDisconnect — a departed player must stop being
// advertised, or joining them fails in a way that looks like a server fault.
func TestArenaRegistrationDroppedOnDisconnect(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	// The joiner sees it, which is what earns them the removal push.
	searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell)

	svc.dropQuickMatchForPlayer(log, host.playerID)

	if got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell); len(got) != 0 {
		t.Errorf("departed player still advertised (%d results)", len(got))
	}
}

// TestUnregisterRemoves covers the explicit withdrawal path.
func TestUnregisterRemoves(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	raw, err := proto.Marshal(&ds2pb.RequestUnregisterQuickMatch{
		OnlineAreaId: proto.Int64(arenaArea),
		CellId:       proto.Int64(arenaCell),
		Mode:         ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleUnregisterQuickMatch(log, host, raw); err != nil {
		t.Fatal(err)
	}

	if got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell); len(got) != 0 {
		t.Errorf("unregistered player still advertised (%d results)", len(got))
	}
}

// The former TestJoinPushUsesTheOddAliasGroup asserted the PC enum's four odd
// values were correct because they matched "the group registered first". That
// theory is superseded: the aliases are two per role, one per venue, so those
// four are simply mode 1. TestPushAliasFormulas below replaces it.

// TestJoinBrokersToHost is the feature: a joiner asks, the host is pushed.
func TestJoinBrokersToHost(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArena(t, svc, log, host, ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	raw, err := proto.Marshal(&ds2pb.RequestJoinQuickMatch{
		OnlineAreaId: proto.Int64(arenaArea),
		CellId:       proto.Int64(arenaCell),
		PlayerId:     proto.Int64(int64(host.playerID)),
		Mode:         ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}
	replyRaw, err := svc.handleJoinQuickMatch(log, joiner, raw)
	if err != nil {
		t.Fatal(err)
	}
	// Request/response per the decompilation, even though the PC protos mark the
	// response "never received".
	var resp ds2pb.RequestJoinQuickMatchResponse
	if err := proto.Unmarshal(replyRaw, &resp); err != nil {
		t.Fatalf("reply does not parse: %v", err)
	}
}

// TestPushAliasFormulas pins the three alias layouts recovered from the
// disassembly. Each manager is instantiated once per mode and registers all of
// its message types at that mode's slice of the block, so an alias identifies a
// (mode, role) pair — not a message type on its own.
//
// Getting this wrong is silent and expensive: 0x3BD, 0x3C1 and 0x3C5 were each
// tested live as invasion rejections and ignored, because they are TARGET pushes
// for modes 1, 2 and 3.
func TestPushAliasFormulas(t *testing.T) {
	t.Run("breakin", func(t *testing.T) {
		// opcode = 0x3B9 + 4*mode + role
		for _, tc := range []struct {
			mode ds2pb.BreakInType
			role int
			want int32
		}{
			{ds2pb.BreakInType_BreakInType_RedEyeOrb, breakInRoleTarget, 0x3B9},
			{ds2pb.BreakInType_BreakInType_RedEyeOrb, breakInRoleReject, 0x3BA},
			{ds2pb.BreakInType_BreakInType_RedEyeOrb, breakInRoleAllow, 0x3BB},
			{ds2pb.BreakInType_BreakInType_BlueEyeOrb, breakInRoleTarget, 0x3C1},
			{ds2pb.BreakInType_BreakInType_BlueEyeOrb, breakInRoleReject, 0x3C2},
		} {
			if got := breakInPushIDFor(tc.mode, tc.role); got != tc.want {
				t.Errorf("breakIn(mode=%v, role=%d) = %#04x, want %#04x",
					tc.mode, tc.role, got, tc.want)
			}
		}
		// 0x03B9 is the one value confirmed live; guard it explicitly.
		if got := breakInPushIDFor(ds2pb.BreakInType_BreakInType_RedEyeOrb, breakInRoleTarget); got != 0x03B9 {
			t.Errorf("the confirmed-live target push moved to %#04x", got)
		}
	})

	t.Run("visitor", func(t *testing.T) {
		// opcode = 0x3C9 + 3*mode + role
		for _, tc := range []struct {
			mode ds2pb.VisitorType
			role int
			want int32
		}{
			{ds2pb.VisitorType_VisitorType_BlueSentinels, visitorRoleVisit, 0x3C9},
			{ds2pb.VisitorType_VisitorType_BlueSentinels, visitorRoleRemove, 0x3CB},
			{ds2pb.VisitorType_VisitorType_BellKeepers, visitorRoleVisit, 0x3CC},
			{ds2pb.VisitorType_VisitorType_Rat, visitorRoleVisit, 0x3CF},
			{ds2pb.VisitorType_VisitorType_Rat, visitorRoleRemove, 0x3D1},
		} {
			if got := visitorPushIDFor(tc.mode, tc.role); got != tc.want {
				t.Errorf("visitor(mode=%v, role=%d) = %#04x, want %#04x",
					tc.mode, tc.role, got, tc.want)
			}
		}
		// VisitorType_None is -1 and must not compute an id below the block.
		if got := visitorPushIDFor(ds2pb.VisitorType_VisitorType_None, visitorRoleVisit); got < visitorPushBase {
			t.Errorf("VisitorType_None produced %#04x, below the block base %#04x",
				got, visitorPushBase)
		}
	})

	t.Run("quickmatch", func(t *testing.T) {
		// opcode = 0x3E0 + 2*role + (1-mode) -- mode-MINOR *and* inverted.
		// Brotherhood (mode 1) owns the EVEN aliases: a live capture of a
		// Brotherhood duel carries a client-built allow at 0x3E4.
		for _, tc := range []struct {
			mode ds2pb.QuickMatchGameMode
			role int
			want int32
		}{
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Blue, quickMatchRoleJoin, 0x3E1},
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, quickMatchRoleJoin, 0x3E0},
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Blue, quickMatchRoleReject, 0x3E3},
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, quickMatchRoleReject, 0x3E2},
			// The one the wire proves.
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, quickMatchRoleAllow, 0x3E4},
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Blue, quickMatchRoleAllow, 0x3E5},
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, quickMatchRoleRemove, 0x3E6},
			{ds2pb.QuickMatchGameMode_QuickMatchGameMode_Blue, quickMatchRoleRemove, 0x3E7},
		} {
			if got := quickMatchPushIDFor(tc.mode, tc.role); got != tc.want {
				t.Errorf("quickMatch(mode=%v, role=%d) = %#04x, want %#04x",
					tc.mode, tc.role, got, tc.want)
			}
		}
	})
}

// TestEveryAliasIsWithinItsBlock — an id outside the registered range is never
// dispatched, so an off-by-one here is a feature that silently does nothing.
func TestEveryAliasIsWithinItsBlock(t *testing.T) {
	for mode := 0; mode <= 3; mode++ {
		for role := 0; role <= 2; role++ {
			if got := breakInPushIDFor(ds2pb.BreakInType(mode), role); got < 0x03B9 || got > 0x03C8 {
				t.Errorf("breakIn(%d,%d) = %#04x, outside 0x03B9-0x03C8", mode, role, got)
			}
		}
	}
	for mode := 0; mode <= 2; mode++ {
		for role := 0; role <= 2; role++ {
			if got := visitorPushIDFor(ds2pb.VisitorType(mode), role); got < 0x03C9 || got > 0x03D1 {
				t.Errorf("visitor(%d,%d) = %#04x, outside 0x03C9-0x03D1", mode, role, got)
			}
		}
	}
	for mode := 0; mode <= 1; mode++ {
		for role := 0; role <= 3; role++ {
			if got := quickMatchPushIDFor(ds2pb.QuickMatchGameMode(mode), role); got < 0x03E0 || got > 0x03E7 {
				t.Errorf("quickMatch(%d,%d) = %#04x, outside 0x03E0-0x03E7", mode, role, got)
			}
		}
	}
}

// TestArenaPrefersOwnMapButStillPairsAcross covers the three-statue behaviour.
//
// Each arena has three statues, each a vote for a different map. You are matched
// at your own map when someone is queued there, and paired across maps when
// nobody is. A strict cell filter would leave two players queued at different
// statues waiting forever while each was visible to the other.
func TestArenaPrefersOwnMapButStillPairsAcross(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	const otherStatue = arenaCell + 10

	// Only the other statue has anyone queued.
	registerArenaAt(t, svc, log, host, otherStatue,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell)
	if len(got) != 1 {
		t.Fatalf("found %d opponents at another statue, want 1 — players at "+
			"different statues in the same arena must still be able to meet", len(got))
	}

	// With both statues occupied, the caller's own map must come first.
	third := newTestSession("samestatue", 3)
	svc.sessions["third"] = third
	registerArenaAt(t, svc, log, third, arenaCell,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	got = searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell)
	if len(got) < 2 {
		t.Fatalf("found %d opponents, want both", len(got))
	}
	if uint32(got[0].GetPlayerId()) != third.playerID {
		t.Errorf("first result is player %d, want %d — the caller's own map should "+
			"be preferred over a cross-map pairing", got[0].GetPlayerId(), third.playerID)
	}
}

// TestArenaStillSeparatesVenues — preferring rather than filtering on the cell
// must not merge the two arenas, which are distinguished by area and mode.
func TestArenaStillSeparatesVenues(t *testing.T) {
	svc, log, host, joiner := signTestService(t)
	registerArenaAt(t, svc, log, host, arenaCell,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood)

	if got := searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Blue, arenaCell); len(got) != 0 {
		t.Errorf("Blue venue returned %d Brotherhood registrations", len(got))
	}
}

func registerArenaAt(t *testing.T, svc *Service, log *slog.Logger, cs *clientSession, cell int64, mode ds2pb.QuickMatchGameMode) {
	t.Helper()
	raw, err := proto.Marshal(&ds2pb.RequestRegisterQuickMatch{
		OnlineAreaId:      proto.Int64(arenaArea),
		CellId:            proto.Int64(cell),
		MatchingParameter: testMatchingParameter(),
		Mode:              mode.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleRegisterQuickMatch(log, cs, raw); err != nil {
		t.Fatal(err)
	}
}

// TestSearchReassertsAvailability covers the race the client creates for itself.
//
// It unregisters immediately BEFORE searching, so an actively-looking player is
// briefly invisible — if the other player searches in that window they see nobody
// and give up, and both then sit in the advertising half of their cycle with
// neither looking. Treating a search as a declaration of availability closes it
// without deciding anything.
func TestSearchReassertsAvailability(t *testing.T) {
	svc, log, host, joiner := signTestService(t)

	// The joiner is NOT registered — it only searches, exactly as the client does
	// straight after unregistering.
	if _, ok := svc.quickMatch.get(joiner.playerID); ok {
		t.Fatal("joiner unexpectedly pre-registered")
	}
	searchArena(t, svc, log, joiner,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell)

	if _, ok := svc.quickMatch.get(joiner.playerID); !ok {
		t.Fatal("a searching player is not advertised; the other side cannot find " +
			"them and both end up waiting")
	}

	// And the other player can now see them.
	found := searchArena(t, svc, log, host,
		ds2pb.QuickMatchGameMode_QuickMatchGameMode_Brotherhood, arenaCell)
	if len(found) != 1 || uint32(found[0].GetPlayerId()) != joiner.playerID {
		t.Errorf("host found %d opponents, want the searching joiner", len(found))
	}
}

// TestAutoPairIsOffByDefault — introducing two waiting players sends a join no
// client asked for, and whether the far side accepts an unsolicited allow is
// unverified. It must stay opt-in.
func TestAutoPairIsOffByDefault(t *testing.T) {
	if config.Default().QuickMatchAutoPair {
		t.Error("QuickMatchAutoPair defaults on; it changes observable client " +
			"behaviour in a way that has never been tested against a real client")
	}
}
