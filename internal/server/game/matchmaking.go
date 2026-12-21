package game

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2datapb"
	"github.com/sstreight/dso/internal/proto/ds2pb"
)

// Matchmaking filters.
//
// Until now every list request returned every online player, because the only
// thing the server knew about anyone was their id. The data to do better has
// been arriving all along in RequestUpdatePlayerStatus (0x03B8): the AllStatus
// blob is ordinary protobuf, not an opaque payload, and it carries soul memory,
// covenant, current activity area and the covenant seals. We simply never parsed
// it. matchProfile is that blob reduced to the fields matching actually needs.
//
// WHY THIS IS WORTH DOING, from a live session on 2026-08-05: a Rat King summon
// was refused 15 times in a row and then succeeded, with no change on our side.
// The client polls on a fixed ~20.5s timer for as long as the crest is equipped,
// and because we returned the same ineligible target every poll, the player saw
// "summoning failed" every 20 seconds for five minutes. The client is the final
// authority on whether it can be summoned and correctly refused each time. Our
// job is to not offer targets that are going to refuse.

// matchProfile is what the server knows about a player for matching purposes.
// The zero value means "no status received yet", which every filter treats as
// unmatchable rather than as a wildcard — see profileKnown.
type matchProfile struct {
	// received distinguishes a genuinely empty profile from an absent one.
	received bool

	soulMemory uint32
	soulLevel  uint32

	// covenant is a pointer rather than a value plus a "known" flag because
	// covenant 0 is a real state — belonging to none — and is indistinguishable
	// from "not told yet" in a plain uint32. A struct literal that sets a
	// covenant cannot then silently read back as 0.
	covenant *uint32

	// onlineActivityArea is the cell the player is doing online activity in, and
	// is 0 when they are not eligible for any of it — resting at a bonfire, in a
	// loading screen, or simply somewhere the game does not host sessions. This
	// single field is what made a rat summon fail 15 times and then succeed: it
	// was 0 while the target sat at a bonfire and became the rat cell when they
	// walked away.
	onlineActivityArea uint32

	// onlineArea is the coarse area id (8-digit, e.g. 40030000 for the Dark
	// Chasm complex), as opposed to onlineActivityArea's cell-level id. Invasion
	// matching uses this rather than the cell: a Cracked Red Eye Orb explicitly
	// reaches any of the three chasms regardless of which one the invader is
	// standing in, so requiring cell equality would enforce a restriction the
	// game does not have.
	onlineArea uint32

	sittingAtBonfire bool

	// humanEffigyBurnt is DS2's deliberate opt-out of invasion: burn an effigy at
	// a bonfire and nobody can break into that world. Nothing else in the profile
	// reflects it, so without reading it we would keep offering a player who has
	// explicitly bought their way out of being invaded.
	humanEffigyBurnt bool

	// Covenant items. A covenant alone is not enough — the seal or crest has to
	// be equipped for the player to take part.
	guardiansSeal   bool
	bellKeepersSeal bool
	crestOfTheRat   bool

	nameEngravedRing   uint32
	disableCrossRegion bool

	// sinnerPoints is DS2's sin counter, and it gates the Cracked Blue Eye Orb —
	// that orb targets only hosts carrying enough sin to be a Sinner.
	//
	// It lives in StatsInfo, a sub-message the profile did not read, which is why
	// a search for a moving "sin" field across PlayerStatus and ItemUsingInfo
	// found nothing while a player was actively accruing it.
	sinnerPoints uint32
	// statsSeen records whether StatsInfo has ever arrived for this player, so
	// "no sin" can be told from "no data yet". Without it, gating on sin would
	// silently exclude everyone whose StatsInfo we have not received.
	statsSeen bool

	// Mirrors of the same two values from MatchingParameter, used only until the
	// status blob supplies them. Kept separate rather than merged so the source
	// of a matching decision stays visible.
	mpSoulMemory uint32
	mpCovenant   uint32
	mpSeen       bool

	// statusFields is a diagnostic mirror of every scalar in the status blob,
	// including the ones we do not model. It exists to answer "which field
	// changed when the client's behaviour changed", which is how
	// online_activity_area_id was identified in the first place.
	//
	// Merged across partial updates like everything else, so it always reflects
	// the client's full current state rather than the last fragment.
	statusFields map[string]uint32
}

// setField records a diagnostic field, allocating on first use.
func (p *matchProfile) setField(name string, v uint32) {
	if p.statusFields == nil {
		p.statusFields = make(map[string]uint32, 24)
	}
	p.statusFields[name] = v
}

// changedFields returns "name=old->new" for every field that differs, plus any
// that are newly present. Sorted, so successive log lines are comparable by eye.
//
// play_time_seconds is deliberately excluded by the caller: it changes on every
// single update and would bury everything else.
func changedFields(before, after map[string]uint32) []string {
	var out []string
	for k, nv := range after {
		if ov, had := before[k]; !had {
			out = append(out, fmt.Sprintf("%s=+%d", k, nv))
		} else if ov != nv {
			out = append(out, fmt.Sprintf("%s=%d->%d", k, ov, nv))
		}
	}
	sort.Strings(out)
	return out
}

// applyStatus MERGES an AllStatus blob into the profile. It must never replace
// it wholesale.
//
// THE CLIENT SENDS PARTIAL UPDATES. Measured live: an occasional full blob of
// ~1336 bytes, and a steady stream of 28-52 byte deltas carrying only what
// changed. An earlier version of this rebuilt the profile from each message, so
// every delta that omitted PlayerLocation reset the activity area to 0 and every
// one that omitted PlayerStatus reset covenant and soul memory. The visible
// effect was a player flickering in and out of their visitor pool several times
// a minute and never being offered to anyone — which looked exactly like the
// filter being too strict, rather than the filter being fed zeroes.
//
// Merging is per FIELD, not per sub-message, because the sub-messages are
// partial too: a PlayerStatus carrying only sitting_at_bonfire must not blank
// soul memory. proto2 optional fields carry explicit presence, so a nil pointer
// means "unchanged" and is distinguishable from a real zero. That distinction is
// the whole mechanism here, and is why these read the pointers directly instead
// of the Get accessors, which cannot tell the two apart.
//
// A failure to parse is not an error: the blob is client-supplied and a
// malformed one should leave the profile untouched, never drop the session.
func (p *matchProfile) applyStatus(blob []byte) {
	var all ds2datapb.AllStatus
	if err := proto.Unmarshal(blob, &all); err != nil {
		return
	}
	p.received = true

	if st := all.GetPlayerStatus(); st != nil {
		if st.SoulMemory != nil {
			p.soulMemory = *st.SoulMemory
		}
		if st.SoulLevel != nil {
			p.soulLevel = *st.SoulLevel
		}
		if st.Covenant != nil {
			cov := *st.Covenant
			p.covenant = &cov
		}
		if st.SittingAtBonfire != nil {
			p.sittingAtBonfire = *st.SittingAtBonfire != 0
		}
		if st.HumanEffigyBurnt != nil {
			p.humanEffigyBurnt = *st.HumanEffigyBurnt != 0
		}
		if st.DisableCrossRegionPlay != nil {
			p.disableCrossRegion = *st.DisableCrossRegionPlay != 0
		}
	}
	if loc := all.GetPlayerLocation(); loc != nil {
		if loc.OnlineActivityAreaId != nil {
			p.onlineActivityArea = *loc.OnlineActivityAreaId
		}
		if loc.OnlineAreaId != nil {
			p.onlineArea = *loc.OnlineAreaId
		}
	}
	if st := all.GetStatsInfo(); st != nil {
		if st.SinnerPoints != nil {
			p.sinnerPoints = *st.SinnerPoints
			p.statsSeen = true
		}
	}

	// Diagnostic capture of everything scalar, modelled or not. The unknown_N
	// fields are the point: one of them is expected to hold whatever the client
	// consults when it refuses an invasion we thought was legal.
	if st := all.GetPlayerStatus(); st != nil {
		type f struct {
			name string
			v    *uint32
		}
		for _, x := range []f{
			{"ps.archetype", st.Archetype},
			{"ps.covenant", st.Covenant},
			{"ps.unknown_4", st.Unknown_4},
			{"ps.unknown_5", st.Unknown_5},
			{"ps.unknown_6", st.Unknown_6},
			{"ps.sitting_at_bonfire", st.SittingAtBonfire},
			{"ps.disable_cross_region", st.DisableCrossRegionPlay},
			{"ps.human_effigy_burnt", st.HumanEffigyBurnt},
			{"ps.unknown_13", st.Unknown_13},
			{"ps.unknown_14", st.Unknown_14},
			{"ps.soul_level", st.SoulLevel},
			{"ps.unknown_16", st.Unknown_16},
			{"ps.unknown_17", st.Unknown_17},
			{"ps.unknown_20", st.Unknown_20},
		} {
			if x.v != nil {
				p.setField(x.name, *x.v)
			}
		}
		// Presence alone is the signal here — it is a timestamp, so its value
		// would change constantly and tell us nothing.
		if st.PhantomLeaveAt != nil {
			p.setField("ps.phantom_leave_at_present", 1)
		}
	}
	// Dried Fingers in particular changes invasion behaviour, so ItemUsingInfo
	// belongs in the same sweep.
	if it := all.GetItemUsingInfo(); it != nil {
		type f struct {
			name string
			v    *uint32
		}
		for _, x := range []f{
			{"item.named_ring_god", it.NamedRingGod},
			{"item.dried_fingers", it.UsingDriedFingers},
			{"item.unknown_3", it.Unknown_3},
			{"item.guardians_seal", it.GuardiansSeal},
			{"item.bell_keepers_seal", it.BellKeepersSeal},
			{"item.crest_of_the_rat", it.CrestOfTheRat},
			{"item.unknown_7", it.Unknown_7},
			{"item.unknown_8", it.Unknown_8},
		} {
			if x.v != nil {
				p.setField(x.name, *x.v)
			}
		}
	}
	// StatsInfo was missing from this sweep, which is why a hunt for a moving
	// sin counter across PlayerStatus and ItemUsingInfo came up empty while a
	// player was actively earning it.
	if st := all.GetStatsInfo(); st != nil {
		type f struct {
			name string
			v    *uint32
		}
		for _, x := range []f{
			{"stats.sinner_points", st.SinnerPoints},
			{"stats.unknown_1", st.Unknown_1},
			{"stats.unknown_2", st.Unknown_2},
			{"stats.unknown_5", st.Unknown_5},
			{"stats.unknown_10", st.Unknown_10},
			{"stats.unknown_12", st.Unknown_12},
			{"stats.unknown_13", st.Unknown_13},
			{"stats.unknown_14", st.Unknown_14},
		} {
			if x.v != nil {
				p.setField(x.name, *x.v)
			}
		}
	}
	if loc := all.GetPlayerLocation(); loc != nil {
		if loc.OnlineAreaId != nil {
			p.setField("loc.online_area", *loc.OnlineAreaId)
		}
		if loc.OnlineActivityAreaId != nil {
			p.setField("loc.activity_area", *loc.OnlineActivityAreaId)
		}
		if loc.CellId != nil {
			p.setField("loc.cell", *loc.CellId)
		}
	}
	if it := all.GetItemUsingInfo(); it != nil {
		if it.GuardiansSeal != nil {
			p.guardiansSeal = *it.GuardiansSeal != 0
		}
		if it.BellKeepersSeal != nil {
			p.bellKeepersSeal = *it.BellKeepersSeal != 0
		}
		if it.CrestOfTheRat != nil {
			p.crestOfTheRat = *it.CrestOfTheRat != 0
		}
		if it.NamedRingGod != nil {
			p.nameEngravedRing = *it.NamedRingGod
		}
	}
}

// applyMatchingParameter records the matching view the client sends with every
// list request. Each field is `required`, so this is complete every time —
// unlike the status blob, which arrives in fragments.
//
// This exists because a player who has just connected, or who has only sent
// deltas so far, would otherwise have a soul memory of 0 and sit in tier 0,
// matching nobody. It fills that gap immediately and is also a useful check on
// the status blob: the two should agree, and a disagreement is worth seeing.
func (p *matchProfile) applyMatchingParameter(mp *ds2pb.MatchingParameter) {
	if mp == nil {
		return
	}
	p.received = true
	p.mpSoulMemory = mp.GetSoulMemory()
	p.mpCovenant = mp.GetCovenant()
	p.mpSeen = true
}

// effectiveSoulMemory prefers the status blob and falls back to the client's own
// MatchingParameter.
func (p matchProfile) effectiveSoulMemory() uint32 {
	if p.soulMemory != 0 {
		return p.soulMemory
	}
	return p.mpSoulMemory
}

// effectiveCovenant does the same, using presence rather than non-zero: covenant
// 0 is the legitimate value for belonging to no covenant.
func (p matchProfile) effectiveCovenant() uint32 {
	if p.covenant != nil {
		return *p.covenant
	}
	return p.mpCovenant
}

// DS2 covenant ids as they appear in PlayerStatus.covenant.
//
// EVERY ONE OF THESE IS CONFIRMED on the wire (2026-08-06). Each was read from a
// live status blob for a player known to be in that covenant, or watched
// changing as they switched. Nothing here rests on the reference list.
//
// Several are corroborated beyond the number itself, by their own content
// working in the same session: Blue Sentinels was followed immediately by a
// successful summon, Rat King by summons at both rat zones, Bell Keepers by a
// defence and a bell, Dragon Remnants by a Dragon Eye sign, and Pilgrims of Dark
// by Dark Chasm invasions.
//
// Brotherhood of Blood (3) was the last to land and is the weakest of the set:
// the id was observed, but the covenant's own content — Undead Purgatory arena
// duels — has only ever been tested by players outside it.
const (
	covenantNone               uint32 = 0
	covenantHeirsOfTheSun      uint32 = 1
	covenantBlueSentinels      uint32 = 2
	covenantBrotherhood        uint32 = 3
	covenantWayOfTheBlue       uint32 = 4
	covenantRatKing            uint32 = 5
	covenantBellKeepers        uint32 = 6
	covenantDragonRemnants     uint32 = 7
	covenantCompanyOfChampions uint32 = 8
	covenantPilgrimsOfDark     uint32 = 9
)

// Cells that host each covenant's auto-summon.
//
// These are online_activity_area_id values, NOT online_area_id — the activity
// area is a cell-level id. Belfry Luna and Doors of Pharros are corroborated by
// live captures (101640 appears in our own visitor traffic, and 103410 is the
// cell every rat poll carried). The others are reference-derived and unverified,
// so an unrecognised cell is logged rather than silently dropped.
var (
	// DIAGNOSTIC ONLY — this gates nothing. It used to gate the trespasser's
	// request in visitor.go, and that was wrong; see the comment there.
	//
	// The two roles are asymmetric and easy to swap. The TRESPASSER is the player
	// standing in the belfry who is about to be invaded, and is the one who
	// REQUESTS the visitor list — the client asks on entering the zone. The
	// DEFENDER is the Bell Keeper covenant member who gets summoned to them, may
	// be anywhere, and has their icon glowing in ordinary areas; visitorPoolFor
	// handles that half and does not gate on position.
	//
	// A belfry spans several cells and there is no reason to think these four are
	// all of them. An unfamiliar cell id in a "bell keeper request from an
	// unmapped cell" warning is how the next one gets found — the request is
	// served either way, so the cost of a gap is a log line rather than a
	// covenant that quietly does nothing.
	//
	// Overridable at runtime with DSO_BELL_KEEPER_CELLS — a comma-separated list
	// REPLACING this set — so a cell can be added from play without a rebuild.
	// Same idea as DSO_BELL_REGION_<mapid> for the toll broadcast, which is a
	// different filter on different ids; see bellRegions in telemetry.go.
	bellKeeperCells = map[uint32]bool{
		// Ours, PS3, from a Bell Keeper summon that worked.
		101640: true, // Belfry Luna zone
		101950: true, // Belfry Sol zone — see below

		// FromSoftware's own live traffic, from the PC capture corpus: their
		// PushRequestVisit carried these at a belfry, and a Bell Keeper's
		// PlayerStatus put area 10160000 with cell 101630. Same maps as ours
		// (1016 Luna, 1019 Sol) but different cells within them — so the two
		// sets corroborate each other rather than conflicting, and the old gate
		// had been rejecting these since it was written.
		// See tasks/live-capture-corpus.md.
		101630: true, // Belfry Luna zone
		101910: true, // Belfry Sol zone
	}

	// All four are CORROBORATED as Bell Keeper cells by FromSoftware's own
	// traffic: the 52 captured PushRequestVisit messages for mode 1 (Bell
	// Keepers) were brokered at exactly these four cells and no others —
	// 101630 x32, 101910 x8, 101640 x8, 101950 x4.
	//
	// "Zone", not "the belfry", because they are not all the belfry room. Position
	// data puts 101950 at x -814..-773 and 101910 at x -582, ~200 units apart, and
	// the player sitting in 101950 identified it from the bonfire as IRON KEEP,
	// THRESHOLD BRIDGE. A Bell Keeper summon still works from there, so the
	// trespass zone genuinely reaches past the belfry itself.
	//
	// This was briefly written up as a mislabelling bug. It is not one — the cell
	// belongs in the map, only the name was too tight. The visit traffic settled
	// it, and the wider cell range seen on RequestGetVisitorList (101610-101670)
	// is not evidence for adding more here, because that request is sent for every
	// visitor type from anywhere, not just Bell Keeper trespass.
)

// isBellKeeperCell reports whether a cell is somewhere a Bell Keeper trespasser
// can be summoned into.
//
// DSO_BELL_KEEPER_CELLS replaces the built-in set entirely, so a cell found by
// play can be added without a rebuild — the map is hand-built and known
// incomplete. An unmapped cell logs a warning naming the id; the request is
// served either way (see visitor.go).
func isBellKeeperCell(cell uint32) bool {
	if raw := os.Getenv("DSO_BELL_KEEPER_CELLS"); raw != "" {
		for _, f := range strings.Split(raw, ",") {
			if v, err := strconv.ParseUint(strings.TrimSpace(f), 10, 32); err == nil && uint32(v) == cell {
				return true
			}
		}
		return false
	}
	return bellKeeperCells[cell]
}

var (
	ratCells = map[uint32]bool{
		// Both CONFIRMED LIVE on 2026-08-05, each read straight off the wire.
		103410: true, // Grave of Saints    (m10_34) -- summons confirmed working
		103320: true, // Doors of Pharros   (m10_33) -- captured on entry

		// Having both settles a labelling conflict rather than just adding a
		// constant. The reference server carries only 103410 and calls it Doors
		// of Pharros; our capture puts Pharros at 103320 and pairs 103410 with
		// area id 10340000 = m10_34 = Grave of Saints. The reference's label is
		// wrong. Its VALUE was right, which is why nothing broke.
		//
		// An earlier version of this map also guessed 103130 for the second
		// zone. That was wrong -- the 1031 prefix is m10_31, Heide's Tower of
		// Flame -- and it is a good illustration of why these are only added
		// from captures now.
	}
)

// The 6-digit activity-area ids decompose as mmmmbb: the first four digits are
// the map (m10_16 -> 1016) and the last two a block within it. Our own captures
// fit that exactly -- activity area 103410 arrived alongside area id 10340000 --
// which is worth stating because no public documentation of this id space could
// be found, so the wire is the only source.

// visitorPoolFor returns which auto-summon pool a player is currently AVAILABLE
// TO BE PULLED INTO, which is not the same as the covenant they belong to.
//
// This distinction cost real debugging time, so it is worth stating plainly.
// The pool is a property of the *target*, and for the Rat King it is inverted:
// you are rat-summonable precisely because you are NOT a rat and are standing in
// a rat area. The in-game covenant text says so outright — "you will not be
// pulled into other people's worlds while you are in the covenant".
//
// Bell Keepers and Blue Sentinels go the other way: the covenant member is the
// one summoned away, so they are in the pool when they hold the seal and are in
// the right place. In every case the REQUESTER is the host and the target is the
// guest who travels.
func visitorPoolFor(p matchProfile) ds2pb.VisitorType {
	if !p.received {
		return ds2pb.VisitorType_VisitorType_None
	}
	// Not in an online activity area means not available to anyone, whatever is
	// equipped. This is the bonfire case.
	if p.onlineActivityArea == 0 {
		return ds2pb.VisitorType_VisitorType_None
	}

	cov := p.effectiveCovenant()
	if p.guardiansSeal && cov == covenantBlueSentinels {
		return ds2pb.VisitorType_VisitorType_BlueSentinels
	}
	// Bell Keepers are NOT required to be standing in a belfry.
	//
	// This gate previously demanded p.onlineActivityArea be Belfry Luna or Sol,
	// taken from the reference server. That has the direction backwards: the
	// defender is summoned TO the belfry from wherever they happen to be, and it
	// is the TRESPASSER who has to be there. Confirmed in game — a Bell Keeper's
	// covenant icon glows, meaning the client considers them summonable, while
	// standing in ordinary areas well away from either belfry.
	//
	// The cost of the old rule was total: a defender anywhere else was never in
	// the pool, so `skipped_wrong_pool` fired on every poll and the covenant
	// could not be summoned at all.
	//
	// The same reference also mislabelled a rat cell, so its area constants have
	// now been wrong twice. Requiring only the covenant and the equipped seal is
	// the narrower claim and the one the evidence supports.
	if p.bellKeepersSeal && cov == covenantBellKeepers {
		return ds2pb.VisitorType_VisitorType_BellKeepers
	}
	// Inverted on purpose: a rat cannot be prey.
	if cov != covenantRatKing && ratCells[p.onlineActivityArea] {
		return ds2pb.VisitorType_VisitorType_Rat
	}
	return ds2pb.VisitorType_VisitorType_None
}

// isInvadable reports whether a player can be broken into at all.
//
// Three ways out, and all three are the player's own doing rather than
// matchmaking policy:
//
//   - resting at a bonfire
//   - having burnt a Human Effigy, DS2's explicit opt-out of invasion
//   - activity area 0, meaning not anywhere the game hosts sessions
//
// Offering a player in any of those states produces an invasion the client
// refuses within a couple of hundred milliseconds, which the invader sees as
// "unable to find a world to invade" — indistinguishable from there being
// nobody online.
func (p matchProfile) isInvadable() bool {
	if !p.received {
		return false
	}
	return !p.sittingAtBonfire && !p.humanEffigyBurnt && p.onlineActivityArea != 0
}

// breakInTierWindow is the invasion soul memory window.
//
// 0 below, 4 above: an invader reaches UP only, never down. This is DS2's
// anti-twink rule and the best-evidenced figure in the whole system — the
// Cracked Red Eye Orb was the probe used to derive the tier table itself.
//
// Briefly made overridable by env var so two out-of-range test characters could
// be forced together. That was removed: a knob that makes the server report
// matches the game would refuse is a trap, and the honest fix is to put the test
// characters in range of each other instead.
var breakInTierWindow = tierWindow{below: 0, above: 4}

// Soul memory tiers — the end value of each band, ascending.
//
// Not verifiable against this binary: these are server-side matchmaking policy
// the client never sees, so they cannot be recovered from the executable, and
// two test accounts cannot derive them either.
//
// Bands 1-43 are solid — every community source agrees character for character,
// and they trace back to systematic black-box testing (save-edited mules with
// binary-searched boundaries) rather than assertion.
//
// The 359,999,999 band is MEDIUM confidence. It is the majority reading and the
// reason this list has 44 entries below it rather than 43, but no published test
// covers it and it only ever separates players above 45M soul memory. Including
// it is the low-risk choice: too many bands merely narrows matching for players
// nobody has, while too few would silently merge them.
//
// Treat the apparent unanimity of sources with care — they descend from roughly
// two lineages, not five independent ones, and at least one widely-copied table
// is a stale snapshot with every lower bound off by one. If matching behaves
// oddly at a band edge, suspect this table first.
var soulMemoryTiers = []uint32{
	9_999, 19_999, 29_999, 39_999, 49_999, 69_999, 89_999, 109_999,
	129_999, 149_999, 179_999, 209_999, 239_999, 269_999, 299_999,
	349_999, 399_999, 449_999, 499_999, 599_999, 699_999, 799_999,
	899_999, 999_999, 1_099_999, 1_199_999, 1_299_999, 1_399_999,
	1_499_999, 1_749_999, 1_999_999, 2_249_999, 2_499_999, 2_749_999,
	2_999_999, 4_999_999, 6_999_999, 8_999_999, 11_999_999, 14_999_999,
	19_999_999, 29_999_999, 44_999_999, 359_999_999, 999_999_999,
}

// soulMemoryTier returns the 0-based band a soul memory value falls in.
func soulMemoryTier(sm uint32) int {
	for i, end := range soulMemoryTiers {
		if sm <= end {
			return i
		}
	}
	return len(soulMemoryTiers) - 1
}

// tierWindow is how far either side of the host's band a guest may sit.
type tierWindow struct{ below, above int }

// Per-covenant windows, as tiers either side of the ITEM USER's own band.
//
// Direction matters and is easy to invert. The window is built around the player
// using the covenant item — the one holding the crest or seal, which is always
// our requester — and it selects who they may be connected to. The reference
// server builds its window around the other party instead, which for invasions
// yields "you invade people at or below you", the opposite of DS2's documented
// anti-twink rule. We take its constants but not its argument order.
//
// An earlier version of this comment called the Rat window authoritative on the
// grounds that the covenant item says so in game. It does not: the item text
// carries no numbers, and the sentence quoted was wiki boilerplate repeated
// across several unrelated items. The value is still well-supported by testing —
// just not by that.
//
// Bell Keepers was same-tier-only here, which was simply too strict and is the
// kind of over-tightening that reads in game as "the covenant is broken".
var visitorTierWindows = map[ds2pb.VisitorType]tierWindow{
	// Both well-supported, though the Rat figure is flagged by the most rigorous
	// tester as not re-verified after patch 1.10.
	ds2pb.VisitorType_VisitorType_Rat:         {below: 1, above: 3},
	ds2pb.VisitorType_VisitorType_BellKeepers: {below: 1, above: 3},
	// DISPUTED: sources split between 5/4 and 7/6, and the wider figure has no
	// published test behind it. The narrower one is the majority, and being a
	// little too strict here shows up as "found nobody", which is far easier to
	// recognise than being too loose. Blue Sentinels is still untested live.
	ds2pb.VisitorType_VisitorType_BlueSentinels: {below: 5, above: 4},
}

// UNIMPLEMENTED, AND BELIEVED REAL: physical distance.
//
// Player observation (2026-08-07) is that auto-summon range includes actual
// distance in map units, not only the soul memory window above. Neither the
// threshold nor the mechanism is known, and it has never been tested here — but
// it is recorded rather than dismissed, because the data for it is on the wire
// and we discard it.
//
// PlayerLocation carries `position` as a Vector of three floats, in every status
// heartbeat, and applyStatus reads only online_area_id and
// online_activity_area_id from that message. So the server has every player's
// x/y/z and does nothing with it.
//
// Two readings, and this does not distinguish them:
//
//   - It is a matchmaking input, and FromSoftware filtered on it. Uploading
//     coordinates to a matchmaking server on every heartbeat otherwise buys
//     nothing.
//   - It is transport. The same blob is handed to the other client as player
//     data when a visit is brokered, and a summoned phantom needs somewhere to
//     spawn, so position may be there for that and never consulted for matching.
//
// The cheap test is two players in the same activity area, far apart, with
// everything else eligible: if the summon finds nobody, distance is real.
//
// Related, same source: the defender's covenant icon does NOT glow everywhere —
// there are a few places it stays dark, and the client decides. The likely
// explanation is already modelled: online_activity_area_id is 0 wherever the
// game does not host sessions, and visitorPoolFor returns None on that. If the
// dark spots turn out to report a non-zero activity area, that hypothesis is
// wrong and something else is deciding.

// soulMemoryMatches reports whether a candidate's soul memory is in range of the
// item user's, given a window. Both are absolute soul memory, not tiers.
func soulMemoryMatches(itemUserSM, candidateSM uint32, w tierWindow) bool {
	user := soulMemoryTier(itemUserSM)
	cand := soulMemoryTier(candidateSM)
	return cand >= user-w.below && cand <= user+w.above
}

// matchmakingEnabled gates the whole filter so a bad table or a wrong area
// constant can be turned off from dso.env without a rebuild, rather than
// leaving the server unable to match anyone.
//
// Defaults ON: an unfiltered list is not a safe fallback, it is the bug.
func matchmakingEnabled() bool {
	v := os.Getenv("DSO_MATCHMAKING_FILTERS")
	if v == "" {
		return true
	}
	on, err := strconv.ParseBool(v)
	return err != nil || on
}
