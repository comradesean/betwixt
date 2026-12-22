package game

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2datapb"
)

// TestBellEarshot pins the client's rule: audible while
// max(0, |P-C| - r) <= 129, so out to r + 129 from the centre.
func TestBellEarshot(t *testing.T) {
	luna, sol := bellEmitters[belfryLunaMap], bellEmitters[belfrySolMap]
	cases := []struct {
		name string
		e    bellEmitter
		dx   float32 // offset from the centre along x
		want bool
	}{
		{"sol centre", sol, 0, true},
		{"sol inside the sphere", sol, 349, true},
		{"sol 470 from centre", sol, 470, true},
		{"sol at r + 129", sol, 479, true},
		{"sol past r + 129", sol, 479.5, false},
		{"sol 500 from centre", sol, 500, false},
		{"luna at r + 129", luna, 189, true},
		{"luna past r + 129", luna, 189.5, false},
	}
	for _, c := range cases {
		got, d := c.e.audibleFrom(c.e.x+c.dx, c.e.y, c.e.z)
		if got != c.want {
			t.Errorf("%s: audible = %v (distance %.2f), want %v", c.name, got, d, c.want)
		}
	}

	// Positions recorded in game with the bell heard (old repo,
	// bellregion_test.go): Servants' Quarters bonfire, 29.4 from Luna; the
	// Earthen Peak elevator arrival in m10_19, 259.3 from Sol's centre.
	if ok, _ := luna.audibleFrom(-184.4, 7.2, 534.3); !ok {
		t.Error("Servants' Quarters bonfire should hear Luna")
	}
	if ok, _ := sol.audibleFrom(-563.10, 170.31, 599.13); !ok {
		t.Error("Earthen Peak elevator arrival should hear Sol")
	}
}

func TestBellRecipient(t *testing.T) {
	sol := bellEmitters[belfrySolMap]
	at := func(area uint32, x, y, z float32) *matchProfile {
		return &matchProfile{onlineArea: area, position: [3]float32{x, y, z}, hasPosition: true}
	}
	cases := []struct {
		name    string
		mode    bellBroadcastMode
		ringMap uint32
		p       *matchProfile
		want    bool
		why     string
	}{
		{"everyone ignores area and position", bellBroadcastEveryone, belfrySolMap, &matchProfile{}, true, bellSendEveryone},
		{"in range", bellBroadcastDistance, belfrySolMap, at(belfrySolMap, sol.x+400, sol.y, sol.z), true, bellSendInRange},
		{"out of range", bellBroadcastDistance, belfrySolMap, at(belfrySolMap, sol.x+500, sol.y, sol.z), false, bellSkipOutOfRange},
		// Area is not checked: in range is enough, whatever map is reported.
		{"in range, other area", bellBroadcastDistance, belfrySolMap, at(10170000, sol.x, sol.y, sol.z), true, bellSendInRange},
		{"in range, area unknown", bellBroadcastDistance, belfrySolMap, at(0, sol.x, sol.y, sol.z), true, bellSendInRange},
		{"no position yet", bellBroadcastDistance, belfrySolMap, &matchProfile{onlineArea: belfrySolMap}, false, bellSkipNoPosition},
		{"map with no bell", bellBroadcastDistance, 10320000, at(10320000, 0, 0, 0), false, bellSkipNoEmitter},
		// region checks the area only; position does not matter.
		{"region: belfry's own map, far away", bellBroadcastRegion, belfrySolMap, at(belfrySolMap, 9999, 0, 0), true, bellSendInRegion},
		{"region: belfry's own map, no position", bellBroadcastRegion, belfrySolMap, &matchProfile{onlineArea: belfrySolMap}, true, bellSendInRegion},
		{"region: in range but other map", bellBroadcastRegion, belfrySolMap, at(10170000, sol.x, sol.y, sol.z), false, bellSkipRegion},
		{"region: other belfry's map", bellBroadcastRegion, belfrySolMap, at(belfryLunaMap, 0, 0, 0), false, bellSkipRegion},
		{"region: area unknown", bellBroadcastRegion, belfryLunaMap, at(0, 0, 0, 0), false, bellSkipRegion},
		{"region: map with no table entry reaches itself", bellBroadcastRegion, 10320000, at(10320000, 0, 0, 0), true, bellSendInRegion},
	}
	for _, c := range cases {
		got, why := bellRecipient(c.mode, c.ringMap, c.p)
		if got != c.want || why != c.why {
			t.Errorf("%s: got (%v, %s), want (%v, %s)", c.name, got, why, c.want, c.why)
		}
	}
}

func TestBellBroadcastSetting(t *testing.T) {
	cases := map[string]bellBroadcastMode{
		"":         bellBroadcastDistance,
		"distance": bellBroadcastDistance,
		"1":        bellBroadcastDistance,
		"typo":     bellBroadcastDistance,
		"all":      bellBroadcastDistance, // not a value; falls back to the safe one
		"everyone": bellBroadcastEveryone,
		"region":   bellBroadcastRegion,
		"Region":   bellBroadcastRegion,
		"Everyone": bellBroadcastEveryone,
		"disabled": bellBroadcastDisabled,
		"0":        bellBroadcastDisabled,
	}
	for v, want := range cases {
		t.Setenv("DSO_BELL_BROADCAST", v)
		if got := bellBroadcast(); got != want {
			t.Errorf("DSO_BELL_BROADCAST=%q: got %s, want %s", v, got, want)
		}
	}
}

func TestTestBellBelfrySetting(t *testing.T) {
	cases := map[string]uint32{"": belfryLunaMap, "luna": belfryLunaMap, "sol": belfrySolMap, "Sol": belfrySolMap}
	for v, want := range cases {
		t.Setenv("DSO_BELL_TEST_BELFRY", v)
		if got := testBellBelfry(); got != want {
			t.Errorf("DSO_BELL_TEST_BELFRY=%q: got %d, want %d", v, got, want)
		}
	}
}

// TestStatusStoresPosition: the distance check depends on applyStatus keeping
// PlayerLocation.position, and on a heartbeat without one leaving it alone.
func TestStatusStoresPosition(t *testing.T) {
	u := func(v uint32) *uint32 { return &v }
	f := func(v float32) *float32 { return &v }
	withPos, err := proto.Marshal(&ds2datapb.AllStatus{
		PlayerLocation: &ds2datapb.PlayerLocation{
			OnlineAreaId: u(belfrySolMap),
			Position:     &ds2datapb.Vector{X: f(-563.10), Y: f(170.31), Z: f(599.13)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	noPos, err := proto.Marshal(&ds2datapb.AllStatus{
		PlayerLocation: &ds2datapb.PlayerLocation{OnlineAreaId: u(belfrySolMap)},
	})
	if err != nil {
		t.Fatal(err)
	}

	var p matchProfile
	p.applyStatus(withPos)
	want := [3]float32{-563.10, 170.31, 599.13}
	if !p.hasPosition || p.position != want {
		t.Fatalf("position = %v (has %v), want %v", p.position, p.hasPosition, want)
	}
	p.applyStatus(noPos)
	if !p.hasPosition || p.position != want {
		t.Errorf("a heartbeat without a position cleared it: %v (has %v)", p.position, p.hasPosition)
	}
}
