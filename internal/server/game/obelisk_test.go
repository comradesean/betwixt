package game

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/sstreight/dso/internal/config"
)

// TestObeliskFMGMatchesStockFile is the anchor for the whole builder.
//
// data/regpush/stock/regulationEnglish.fmg is the real file, extracted from the
// game's own regulation archive, and its bytes were compared word for word
// against the client's live buffer at guest 0x312883F0. If the builder can
// reproduce it exactly from its own text, every field it writes is right.
func TestObeliskFMGMatchesStockFile(t *testing.T) {
	stock, err := os.ReadFile("../../../data/regpush/stock/regulationEnglish.fmg")
	if err != nil {
		t.Skipf("stock FMG not available: %v", err)
	}

	got, err := buildObeliskFMG("The letters are worn beyond recognition.")
	if err != nil {
		t.Fatalf("buildObeliskFMG: %v", err)
	}
	if !bytes.Equal(got, stock) {
		t.Errorf("built FMG differs from the stock file\n got %d bytes: % x\nwant %d bytes: % x",
			len(got), got, len(stock), stock)
	}
}

func TestObeliskFMGStructure(t *testing.T) {
	const text = "Hello"
	got, err := buildObeliskFMG(text)
	if err != nil {
		t.Fatalf("buildObeliskFMG: %v", err)
	}

	if n := binary.BigEndian.Uint32(got[0x04:]); int(n) != len(got) {
		t.Errorf("size field = %d, want %d", n, len(got))
	}
	// The applier relocates exactly this field (*(dst+20) += dst) and nothing
	// else, so it has to be the offset of the string-offset table.
	if n := binary.BigEndian.Uint32(got[0x14:]); n != 0x28 {
		t.Errorf("offset-table pointer = %#x, want 0x28", n)
	}
	if n := binary.BigEndian.Uint32(got[0x28:]); n != obeliskHeaderLen {
		t.Errorf("string offset = %#x, want %#x", n, obeliskHeaderLen)
	}
	for _, off := range []int{0x20, 0x24} {
		if n := binary.BigEndian.Uint32(got[off:]); n != obeliskStringID {
			t.Errorf("id at +%#x = %d, want %d", off, n, obeliskStringID)
		}
	}

	want := utf16.Encode([]rune(text))
	for i, u := range want {
		if n := binary.BigEndian.Uint16(got[obeliskHeaderLen+i*2:]); n != u {
			t.Fatalf("unit %d = %#04x, want %#04x", i, n, u)
		}
	}
	if n := binary.BigEndian.Uint16(got[obeliskHeaderLen+len(want)*2:]); n != 0 {
		t.Errorf("string is not NUL terminated: %#04x", n)
	}
}

// TestObeliskFMGRejectsOversize guards the one mistake that corrupts the client
// rather than merely failing. Neither apply route compares the payload against
// the destination, and the destination for this resource is 1024 bytes.
func TestObeliskFMGRejectsOversize(t *testing.T) {
	if _, err := buildObeliskFMG(strings.Repeat("A", 4096)); err == nil {
		t.Fatal("oversize text was accepted; it must be rejected, never truncated")
	}
	// The largest text that still fits must be accepted, so the cap is not
	// quietly stricter than advertised.
	fits := (obeliskMaxBytes-obeliskHeaderLen)/2 - 1
	got, err := buildObeliskFMG(strings.Repeat("A", fits))
	if err != nil {
		t.Fatalf("%d characters should fit in %d bytes: %v", fits, obeliskMaxBytes, err)
	}
	if len(got) > obeliskMaxBytes {
		t.Errorf("built %d bytes, over the %d cap", len(got), obeliskMaxBytes)
	}
}

func TestObeliskFMGNewlineEscape(t *testing.T) {
	got, err := buildObeliskFMG(`one\ntwo`)
	if err != nil {
		t.Fatalf("buildObeliskFMG: %v", err)
	}
	want := utf16.Encode([]rune("one\ntwo"))
	for i, u := range want {
		if n := binary.BigEndian.Uint16(got[obeliskHeaderLen+i*2:]); n != u {
			t.Fatalf("unit %d = %#04x, want %#04x (\\n was not unescaped)", i, n, u)
		}
	}
}

// fmgText decodes the FMG's single string back out, so a selection test can
// assert on the text the client would read rather than on builder output.
func fmgText(t *testing.T, data []byte) string {
	t.Helper()
	var units []uint16
	for off := obeliskHeaderLen; off+1 < len(data); off += 2 {
		u := binary.BigEndian.Uint16(data[off:])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}

// obeliskStates is a three-state section with gaps: past, active, future.
func obeliskStates(now time.Time) []config.ObeliskState {
	hour := time.Hour
	return []config.ObeliskState{
		{Start: now.Add(-48 * hour), End: now.Add(-24 * hour), Text: "past"},
		{Start: now.Add(-hour), End: now.Add(hour), Text: "active"},
		{Start: now.Add(24 * hour), End: now.Add(48 * hour), Text: "future"},
	}
}

func TestObeliskPushSelectsActiveState(t *testing.T) {
	svc, log, _ := testService(t)
	svc.cfg.Schedule = &config.Schedule{
		Obelisk: config.ObeliskSection{States: obeliskStates(time.Now())},
	}
	svc.cfg.ScheduleMode = config.ScheduleModeDates

	got := svc.obeliskPush(log)
	if len(got) != 1 {
		t.Fatalf("got %d pushes, want 1", len(got))
	}
	if got[0].path != obeliskResourceName {
		t.Errorf("path = %q, want %q", got[0].path, obeliskResourceName)
	}
	if text := fmgText(t, got[0].data); text != "active" {
		t.Errorf("text = %q, want %q", text, "active")
	}
}

// A gap means no state is active: no push, and the stone rests at the stock
// worn-letters default. So does no schedule at all.
func TestObeliskPushGapLeavesStockWorld(t *testing.T) {
	svc, log, _ := testService(t)
	hour := time.Hour
	now := time.Now()

	if got := svc.obeliskPush(log); got != nil {
		t.Fatalf("nil schedule pushed %d entries, want none", len(got))
	}

	svc.cfg.Schedule = &config.Schedule{Obelisk: config.ObeliskSection{States: []config.ObeliskState{
		{Start: now.Add(-48 * hour), End: now.Add(-24 * hour), Text: "past"},
		{Start: now.Add(24 * hour), End: now.Add(48 * hour), Text: "future"},
	}}}
	svc.cfg.ScheduleMode = config.ScheduleModeDates
	if got := svc.obeliskPush(log); got != nil {
		t.Fatalf("gap pushed %d entries, want none (stock world)", len(got))
	}
}

// Rotation mode: the same section warps against the anchor. An anchor 48.5h
// before now puts pos inside the middle state's relative window; an anchor
// 40h before it lands in the gap, and the gap survives the loop.
func TestObeliskPushRotationMode(t *testing.T) {
	svc, log, _ := testService(t)
	svc.cfg.Schedule = &config.Schedule{
		Obelisk: config.ObeliskSection{States: obeliskStates(time.Now())},
	}
	svc.cfg.ScheduleMode = config.ScheduleModeRotation

	now := time.Now()
	svc.cfg.ScheduleReplayStart = now.Add(-48*time.Hour - 30*time.Minute).Format(time.RFC3339)
	got := svc.obeliskPush(log)
	if len(got) != 1 {
		t.Fatalf("got %d pushes, want 1", len(got))
	}
	if text := fmgText(t, got[0].data); text != "active" {
		t.Errorf("text = %q, want %q", text, "active")
	}

	svc.cfg.ScheduleReplayStart = now.Add(-40 * time.Hour).Format(time.RFC3339)
	if got := svc.obeliskPush(log); got != nil {
		t.Fatalf("gap anchor pushed %d entries, want none", len(got))
	}
}
