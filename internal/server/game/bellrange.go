package game

import (
	"math"
	"os"
	"strings"
)

// Who is sent a bell toll, and which bell the test timer rings.
//
// The client cannot tell which bell rang: 0x03EF sets a latch and the loaded
// belfry map plays its own bell. So the server decides who hears it, and with
// DSO_BELL_BROADCAST=distance it does that the way the client decides
// audibility.
// From the v1.10 EBOOT (tasks/bell-broadcast.md, "Who can hear it"):
//
//   - Each bell is an MSB sphere region with sound 9601111. A sphere region gets
//     a sphere sound source (0xC3C704 / 0xFACDF4). Its distance method
//     (0xFACAF4, via 0xFAC7AC) puts the emitter on the listener when the
//     listener is inside the sphere (|P-C|^2 < r^2, distance 0), and otherwise
//     on the sphere's surface point nearest the listener (distance |P-C| - r).
//   - 0xF9EF48 takes the nearest listener's distance and 0xFA2FF8 mutes the
//     sound while it exceeds the event's StopDistance, 129 for the bell
//     (a009601111 in the m1016 and m1019 FMOD banks).
//
// So the bell is audible when max(0, |P-C| - r) <= 129. The client's listener
// is believed to be the camera; the server only has the character's position
// from the status heartbeat, so it uses that.

// bellStopDistance is the bell event's StopDistance from the FMOD bank.
const bellStopDistance float32 = 129

// bellEmitter is a belfry's bell sphere, from its map's MSB.
type bellEmitter struct {
	name    string
	x, y, z float32
	radius  float32
}

const (
	belfryLunaMap uint32 = 10160000
	belfrySolMap  uint32 = 10190000
)

// bellEmitters is keyed by the ringing belfry's map id (field 3 of 0x03EF).
//
//	m10_16_00_00.msb  region 12000  sound 9601111  sphere r = 60
//	m10_19_00_00.msb  region 10010  sound 9601111  sphere r = 350
var bellEmitters = map[uint32]bellEmitter{
	belfryLunaMap: {name: "Belfry Luna", x: -176.736, y: 23.205, z: 510.902, radius: 60},
	belfrySolMap:  {name: "Belfry Sol", x: -814, y: 216, z: 645, radius: 350},
}

// audibleFrom reports whether the client would play this bell for a listener
// at (x, y, z), and the distance it would test. Float32 throughout, as on the
// client.
func (e bellEmitter) audibleFrom(x, y, z float32) (bool, float32) {
	dx, dy, dz := x-e.x, y-e.y, z-e.z
	d2 := dx*dx + dy*dy + dz*dz
	if d2 < e.radius*e.radius {
		return true, 0
	}
	d := float32(math.Sqrt(float64(d2))) - e.radius
	return d <= bellStopDistance, d
}

// Why a player was or was not sent a toll; also the log's per-reason counts.
const (
	bellSendEveryone   = "everyone"
	bellSendInRange    = "in_range"
	bellSendInRegion   = "in_region"
	bellSkipRegion     = "out_of_region"
	bellSkipNoEmitter  = "no_emitter"
	bellSkipNoPosition = "no_position"
	bellSkipOutOfRange = "out_of_range"
)

// bellRecipient decides whether a player with profile p is sent a toll rung in
// ringMap, given that DSO_BELL_BROADCAST is not disabled.
//
// With everyone, every player is sent it. With distance, the only test is the
// client's own: the player's last reported position has to be in earshot of
// the bell. A player with no position yet is not sent it, and nor is anyone
// for a map with no bell in bellEmitters.
//
// With distance the player's area is not checked. Coordinates are per map, so
// a player in another map whose position happens to fall in range is sent the
// toll too.
//
// With region, the only test is the player's area (bellReaches): the toll goes
// to players in the belfry's own map, wherever they stand in it.
func bellRecipient(mode bellBroadcastMode, ringMap uint32, p *matchProfile) (bool, string) {
	switch mode {
	case bellBroadcastEveryone:
		return true, bellSendEveryone
	case bellBroadcastRegion:
		if !bellReaches(ringMap, p.onlineArea) {
			return false, bellSkipRegion
		}
		return true, bellSendInRegion
	}
	e, ok := bellEmitters[ringMap]
	if !ok {
		return false, bellSkipNoEmitter
	}
	if !p.hasPosition {
		return false, bellSkipNoPosition
	}
	if ok, _ := e.audibleFrom(p.position[0], p.position[1], p.position[2]); !ok {
		return false, bellSkipOutOfRange
	}
	return true, bellSendInRange
}

// Values of DSO_BELL_BROADCAST.
type bellBroadcastMode int

const (
	bellBroadcastDisabled bellBroadcastMode = iota
	bellBroadcastDistance
	bellBroadcastEveryone
	bellBroadcastRegion
)

func (m bellBroadcastMode) String() string {
	switch m {
	case bellBroadcastEveryone:
		return "everyone"
	case bellBroadcastDistance:
		return "distance"
	case bellBroadcastRegion:
		return "region"
	default:
		return "disabled"
	}
}

// bellBroadcast reads DSO_BELL_BROADCAST, which applies to real rings and the
// test toll alike:
//
//	distance  only players in earshot of the bell rung are sent it (default;
//	          unset and the old value 1 mean this too)
//	region    only players whose area is the belfry's map are sent it
//	everyone  every player is sent it
//	disabled  no tolls are sent (the old value 0 means this too)
//
// Anything else is read as distance, so a typo neither silences bells nor
// rings the wrong one.
func bellBroadcast() bellBroadcastMode {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DSO_BELL_BROADCAST"))) {
	case "disabled", "0":
		return bellBroadcastDisabled
	case "everyone":
		return bellBroadcastEveryone
	case "region":
		return bellBroadcastRegion
	default:
		return bellBroadcastDistance
	}
}

// testBellBelfry reads DSO_BELL_TEST_BELFRY, the bell the test timer
// (DSO_BELL_TEST_SECONDS) rings: luna (default) or sol.
func testBellBelfry() uint32 {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("DSO_BELL_TEST_BELFRY")), "sol") {
		return belfrySolMap
	}
	return belfryLunaMap
}

// bellRegions maps a ringing belfry's map id to the areas its toll reaches with
// DSO_BELL_BROADCAST=region. A belfry always reaches its own map, and only that:
//
//   - The client cannot tell which bell rang, so a toll delivered to the other
//     belfry's map rings that map's bell (seen on PS3, 2026-08-08).
//   - In captures of FromSoftware's server, a client in one belfry's map heard
//     the other belfry's bell 0 times out of 6, and its own 27 times out of 29.
//   - 10160000 covers Belfry Luna, the Servants' Quarters bonfire and part of the
//     Lost Bastille (activity area 101670); 10190000 is Iron Keep with Belfry Sol.
var bellRegions = map[uint32][]uint32{
	belfryLunaMap: {belfryLunaMap},
	belfrySolMap:  {belfrySolMap},
}

// bellReaches reports whether a toll from ringMap reaches a player in area. An
// unknown area (0, no status received yet) is not reached: a false positive
// rings the wrong bell, a false negative costs one person one toll. A belfry
// with no entry reaches only its own map.
func bellReaches(ringMap, area uint32) bool {
	if area == 0 {
		return false
	}
	reach, ok := bellRegions[ringMap]
	if !ok {
		return area == ringMap
	}
	for _, m := range reach {
		if m == area {
			return true
		}
	}
	return false
}
