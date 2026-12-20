package game

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sstreight/dso/internal/config"
)

const (
	stockLotParam    = "../../../data/regpush/stock/ItemLotParam2_SvrEvent.param"
	stockOnlineParam = "../../../data/regpush/stock/OnlineEventParam.param"
)

// TestEventChestPayloadsKeepTheirSize guards the constraint that fails silently
// on the console: the client compares a pushed param's size against the loaded
// resource's and discards any mismatch without a word (0x770DE4).
//
// Editing in place cannot change a length, which is the point — but nothing
// stops a future change from rebuilding a param instead, and the console would
// not tell us. So the invariant is asserted here where it is loud.
func TestEventChestPayloadsKeepTheirSize(t *testing.T) {
	lot := mustReadOrSkip(t, stockLotParam)
	before := len(lot)

	if err := setParamRowU32(lot, eventChestLotRow, eventChestItemOffset, 5610000); err != nil {
		t.Fatalf("set item: %v", err)
	}
	if err := setParamRowU8(lot, eventChestLotRow, eventChestQuantityOffset, 3); err != nil {
		t.Fatalf("set quantity: %v", err)
	}
	if len(lot) != before {
		t.Fatalf("lot param changed length: %d -> %d", before, len(lot))
	}

	online := mustReadOrSkip(t, stockOnlineParam)
	before = len(online)
	if err := setParamRowU16(online, 0, eventChestThresholdOffset, 7); err != nil {
		t.Fatalf("set threshold: %v", err)
	}
	if len(online) != before {
		t.Fatalf("online event param changed length: %d -> %d", before, len(online))
	}
}

// TestEventChestFieldOffsets pins the field offsets against the real files.
//
// The item offset is not a guess: the stock row holds 0x0399EFA0 = 60420000, and
// the chest handed over a Torch on 2026-08-06. If a future edit moves this
// constant, that live evidence is what it would be contradicting.
func TestEventChestFieldOffsets(t *testing.T) {
	lot := mustReadOrSkip(t, stockLotParam)
	row, err := paramRowOffset(lot, eventChestLotRow)
	if err != nil {
		t.Fatalf("row %d not found: %v", eventChestLotRow, err)
	}
	if got := binary.BigEndian.Uint32(lot[row+eventChestItemOffset:]); got != 60420000 {
		t.Errorf("stock item id = %d, want 60420000 (Torch, confirmed by live claim)", got)
	}
	// The quantity byte backs the schedule's quantity field: the shipped event
	// lots sit at 1 (docs/regulation-format.md section 8.1). If a future layout
	// reading moved this byte, quantity pushes would silently hit the wrong field.
	if got := lot[row+eventChestQuantityOffset]; got != 1 {
		t.Errorf("stock quantity byte = %d, want 1 (shipped event lots are single-quantity)", got)
	}

	online := mustReadOrSkip(t, stockOnlineParam)
	row, err = paramRowOffset(online, 0)
	if err != nil {
		t.Fatalf("OnlineEventParam row 0 not found: %v", err)
	}
	if got := binary.BigEndian.Uint16(online[row+eventChestThresholdOffset:]); got != 0 {
		t.Errorf("stock threshold = %d, want 0 — the reason the chest never armed offline", got)
	}
}

// TestParamRowOffsetRejectsMissingRows — a silent zero here would write the item
// id over a param header and push a corrupt file.
func TestParamRowOffsetRejectsMissingRows(t *testing.T) {
	lot := mustReadOrSkip(t, stockLotParam)
	if _, err := paramRowOffset(lot, 999999999); err == nil {
		t.Error("paramRowOffset accepted a row id that does not exist")
	}
	if err := setParamRowU32(lot, 999999999, eventChestItemOffset, 1); err == nil {
		t.Error("setParamRowU32 accepted a row id that does not exist")
	}
}

func mustReadOrSkip(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		// /data/ is not in the repo; these are extracted from game data.
		t.Skipf("stock param not built: %v", err)
	}
	return b
}

// The selection math both consumers share (schedule.go). Dates mode matches
// entries literally: half-open [start, end) windows against the wall clock.

func TestActiveScheduleIndexDatesMode(t *testing.T) {
	base := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	hour := time.Hour
	windows := []scheduleWindow{
		{base, base.Add(24 * hour)},
		{base.Add(72 * hour), base.Add(96 * hour)},
	}
	tests := []struct {
		name    string
		now     time.Time
		wantOrd int
		wantOK  bool
	}{
		{"before first", base.Add(-hour), 0, false},
		{"at first start, inclusive", base, 0, true},
		{"inside first", base.Add(12 * hour), 0, true},
		{"at first end, exclusive", base.Add(24 * hour), 0, false},
		{"in the gap", base.Add(48 * hour), 0, false},
		{"inside second", base.Add(80 * hour), 1, true},
		{"at last end, exclusive", base.Add(96 * hour), 0, false},
		{"after last", base.Add(200 * hour), 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ord, cycle, ok, err := activeScheduleIndex(windows, config.ScheduleModeDates, "", tc.now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if ord != tc.wantOrd {
				t.Errorf("ordinal = %d, want %d", ord, tc.wantOrd)
			}
			if cycle != 0 {
				t.Errorf("dates mode cycle = %d, want 0", cycle)
			}
		})
	}
}

// Rotation mode warps the section against the anchor: cycleLength = lastEnd -
// firstStart, cycle = floor(elapsed / cycleLength), pos = elapsed mod
// cycleLength, entries matched by their relative window. Gaps survive the
// loop, and the cycle counter rolls over with it.

func TestActiveScheduleIndexRotationMode(t *testing.T) {
	anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hour := time.Hour
	// One 4-day cycle: first entry day 0-1, gap day 1-3, second entry day 3-4,
	// so cycleLength = 96h and the relative windows are [0,24h) and [72h,96h).
	windows := []scheduleWindow{
		{anchor, anchor.Add(24 * hour)},
		{anchor.Add(72 * hour), anchor.Add(96 * hour)},
	}
	tests := []struct {
		name    string
		now     time.Time
		wantOrd int
		wantCyc int64
		wantOK  bool
	}{
		{"inside first, cycle 0", anchor.Add(12 * hour), 0, 0, true},
		{"in the gap, cycle 0", anchor.Add(36 * hour), 0, 0, false},
		{"inside second, cycle 0", anchor.Add(80 * hour), 1, 0, true},
		{"exact cycle boundary rolls to cycle 1", anchor.Add(96 * hour), 0, 1, true},
		{"one cycle past the end wraps into the first entry", anchor.Add(108 * hour), 0, 1, true},
		{"rollover preserves the gap", anchor.Add(132 * hour), 0, 1, false},
		{"several cycles out", anchor.Add(5*96*hour + 80*hour), 1, 5, true},
		{"before the anchor never replays", anchor.Add(-hour), 0, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ord, cycle, ok, err := activeScheduleIndex(windows, config.ScheduleModeRotation,
				anchor.Format(time.RFC3339), tc.now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if ord != tc.wantOrd {
				t.Errorf("ordinal = %d, want %d", ord, tc.wantOrd)
			}
			if cycle != tc.wantCyc {
				t.Errorf("cycle = %d, want %d", cycle, tc.wantCyc)
			}
		})
	}
}

// Bad input is an error or the stock world, never a silent fallback: the old
// period/epoch helpers invented a week and a 2026 date when config was
// unusable, and that class of behaviour is gone.

func TestActiveScheduleIndexRejectsBadInput(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	windows := []scheduleWindow{{now.Add(-time.Hour), now.Add(time.Hour)}}

	if _, _, _, err := activeScheduleIndex(windows, config.ScheduleModeRotation,
		"not-a-time", now); err == nil {
		t.Error("an unparseable rotation anchor must be an error, not a fallback")
	}
	if _, _, _, err := activeScheduleIndex(windows, config.ScheduleMode("nonsense"),
		"", now); err == nil {
		t.Error("an unknown schedule mode must be an error")
	}
	if _, _, ok, err := activeScheduleIndex(nil, config.ScheduleModeDates, "", now); ok || err != nil {
		t.Errorf("empty section: ok = %v, err = %v; want false, nil", ok, err)
	}
}

// Config.Validate trims the rotation anchor before parsing it, because an
// env-file value can carry padding inside quotes. Every runtime parse must
// trim the same way, or a padded anchor boots clean and then fails at every
// push — the obelisk refusing its FMG, the chest never resolving.
func TestRotationAnchorPaddingTolerated(t *testing.T) {
	anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hour := time.Hour
	windows := []scheduleWindow{
		{anchor, anchor.Add(24 * hour)},
		{anchor.Add(72 * hour), anchor.Add(96 * hour)},
	}
	padded := "\t " + anchor.Format(time.RFC3339) + "  "
	now := anchor.Add(12 * hour)

	ord, cycle, ok, err := activeScheduleIndex(windows, config.ScheduleModeRotation, padded, now)
	if err != nil {
		t.Fatalf("padded anchor rejected by activeScheduleIndex: %v", err)
	}
	if !ok || ord != 0 || cycle != 0 {
		t.Errorf("padded anchor: ord = %d, cycle = %d, ok = %v; want 0, 0, true", ord, cycle, ok)
	}

	sc := &config.Schedule{Chest: config.ChestSection{
		Periods: []config.ChestPeriod{{Start: anchor, End: anchor.Add(24 * hour),
			Items: []config.ChestItem{{Item: 1}}}},
	}}
	next, hasNext, err := nextScheduleBoundary(sc, config.ScheduleModeRotation, padded, now)
	if err != nil {
		t.Fatalf("padded anchor rejected by nextScheduleBoundary: %v", err)
	}
	if want := anchor.Add(24 * hour); !hasNext || !next.Equal(want) {
		t.Errorf("next boundary = %v, hasNext = %v; want %v, true", next, hasNext, want)
	}
}

// The threshold ladder must never repeat or regress a value: a threshold at
// or below one already spent leaves the chest dead for that character.

func TestChestThresholdLadderIsMonotonic(t *testing.T) {
	const (
		counter = 1000
		n       = 12
	)
	prev := uint64(0)
	for cycle := int64(0); cycle < 5; cycle++ {
		for ord := 0; ord < n; ord++ {
			got := chestThreshold(counter, ord, cycle, n)
			if got <= prev {
				t.Fatalf("threshold not monotonic at cycle %d ordinal %d: %d <= %d",
					cycle, ord, got, prev)
			}
			prev = got
		}
	}
	// Dates mode is the cycle-0 slice of the same ladder: counter + ordinal.
	for ord := 0; ord < n; ord++ {
		if got, want := chestThreshold(counter, ord, 0, n), uint64(counter+ord); got != want {
			t.Fatalf("dates-mode threshold = %d, want %d", got, want)
		}
	}
}

// writeSyntheticParam builds a minimal valid PARAM file: the layout is fully
// determined by paramRowOffset's contract (rowCount at +0x0A, an index of
// (id, dataOffset, nameOffset) triples at +0x40), so the selection and
// threshold wiring can be tested everywhere — not only on a machine with the
// operator's extracted game data in /data/.
func writeSyntheticParam(t *testing.T, dir, name string, rowID uint32, rowLen int) string {
	t.Helper()
	const indexAt = 0x40
	dataAt := indexAt + 12
	buf := make([]byte, dataAt+rowLen)
	binary.BigEndian.PutUint16(buf[0x0A:], 1)                   // one row
	binary.BigEndian.PutUint32(buf[indexAt:], rowID)            // row id
	binary.BigEndian.PutUint32(buf[indexAt+4:], uint32(dataAt)) // data offset
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEventChestPushesSelectActivePeriod(t *testing.T) {
	dir := t.TempDir()
	// The lot row must be big enough for the widest write setChestSlots makes:
	// the weight field of the last used slot (0x54 + 4*(n-1) + 4). Ten slots
	// need 0x54+40 = 0x7C bytes; use the full stock row length so the synthetic
	// file matches what the real param carries.
	lotPath := writeSyntheticParam(t, dir, "lot.param", eventChestLotRow, 0x7C)
	onlinePath := writeSyntheticParam(t, dir, "online.param", 0, eventChestThresholdOffset+2)

	hour := time.Hour
	now := time.Now()
	periods := []config.ChestPeriod{
		{Start: now.Add(-48 * hour), End: now.Add(-24 * hour),
			Items: []config.ChestItem{{Item: 111, Quantity: 1}}}, // past
		{Start: now.Add(-hour), End: now.Add(hour),
			Items: []config.ChestItem{{Item: 222, Quantity: 3}}}, // active in dates mode
		{Start: now.Add(24 * hour), End: now.Add(48 * hour),
			Items: []config.ChestItem{{Item: 333, Quantity: 5}}}, // future
	}

	tests := []struct {
		name        string
		mode        config.ScheduleMode
		replayStart string
		wantItem    uint32
		wantQty     uint8
		wantThresh  uint16
	}{
		{
			name:       "dates mode picks the literal window",
			mode:       config.ScheduleModeDates,
			wantItem:   222,
			wantQty:    3,
			wantThresh: 1001, // counter 1000 + ordinal 1
		},
		{
			name:        "rotation mode warps against the anchor",
			mode:        config.ScheduleModeRotation,
			replayStart: now.Add(-144 * hour).Format(time.RFC3339),
			// cycleLength 96h, elapsed 144h: cycle 1, pos 48h — the middle
			// period again, but the threshold carries the cycle term.
			wantItem:   222,
			wantQty:    3,
			wantThresh: uint16(1000 + 1*3 + 1),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, log, _ := testService(t)
			svc.cfg.Schedule = &config.Schedule{Chest: config.ChestSection{Periods: periods}}
			svc.cfg.ScheduleMode = tc.mode
			svc.cfg.ScheduleReplayStart = tc.replayStart
			svc.cfg.EventChestLotParamFile = lotPath
			svc.cfg.EventChestOnlineEventFile = onlinePath

			pushes := svc.eventChestPushes(log)
			if len(pushes) != 2 {
				t.Fatalf("got %d pushes, want 2 (lot, then arm)", len(pushes))
			}
			if pushes[0].path != svrEventLotParamName || pushes[1].path != onlineEventParamName {
				t.Fatalf("push order = %q then %q, want lot before arm",
					pushes[0].path, pushes[1].path)
			}

			row, err := paramRowOffset(pushes[0].data, eventChestLotRow)
			if err != nil {
				t.Fatalf("lot row: %v", err)
			}
			if item := binary.BigEndian.Uint32(pushes[0].data[row+eventChestItemOffset:]); item != tc.wantItem {
				t.Errorf("item = %d, want %d", item, tc.wantItem)
			}
			if qty := pushes[0].data[row+eventChestQuantityOffset]; qty != tc.wantQty {
				t.Errorf("quantity = %d, want %d", qty, tc.wantQty)
			}
			row, err = paramRowOffset(pushes[1].data, 0)
			if err != nil {
				t.Fatalf("online row: %v", err)
			}
			if thresh := binary.BigEndian.Uint16(pushes[1].data[row+eventChestThresholdOffset:]); thresh != tc.wantThresh {
				t.Errorf("threshold = %d, want %d", thresh, tc.wantThresh)
			}
		})
	}
}

// TestSetChestSlotsWritesEveryFieldOfEveryUsedSlot pins the builder's full
// slot layout: the push-level test above asserts only slot 0's id and
// quantity, so a stride or offset regression in the per-slot loop would pass
// CI unnoticed. This drives setChestSlots directly on a row seeded with the
// stock layout (slot 0 = Torch, slots 1-9 sentinel) and checks id, quantity,
// enable flag and weight for every USED slot, that unused slots keep their
// stock values, and that the header bytes are untouched.
func TestSetChestSlotsWritesEveryFieldOfEveryUsedSlot(t *testing.T) {
	dir := t.TempDir()
	lotPath := writeSyntheticParam(t, dir, "lot.param", eventChestLotRow, 0x7C)
	data, err := os.ReadFile(lotPath)
	if err != nil {
		t.Fatal(err)
	}
	row := 0x4C // writeSyntheticParam packs one row right after the index
	// Seed the stock layout: slot 0 = 60420000 qty 1 enable 1 weight 1.0,
	// slots 1-9 sentinel id 10 with zero quantity/enable/weight.
	for j := range chestSlotCount {
		binary.BigEndian.PutUint32(data[row+eventChestItemOffset+j*chestSlotStride:], 10)
	}
	data[row+eventChestQuantityOffset] = 1
	data[row+eventChestEnableOffset] = 1
	binary.BigEndian.PutUint32(data[row+eventChestItemOffset:], 60420000)
	binary.BigEndian.PutUint32(data[row+eventChestWeightOffset:], math.Float32bits(1.0))
	headerBefore := append([]byte(nil), data[row:row+4]...)

	items := []config.ChestItem{
		{Item: 61100000, Quantity: 2},
		{Item: 61110000, Quantity: 3},
	}
	if err := setChestSlots(data, eventChestLotRow, items); err != nil {
		t.Fatalf("setChestSlots: %v", err)
	}

	wantWeight := math.Float32bits(1.0)
	for j, it := range items {
		if got := binary.BigEndian.Uint32(data[row+eventChestItemOffset+j*chestSlotStride:]); got != uint32(it.Item) {
			t.Errorf("slot %d: item id = %d, want %d", j, got, it.Item)
		}
		if got := data[row+eventChestQuantityOffset+j]; got != it.Quantity {
			t.Errorf("slot %d: quantity = %d, want %d", j, got, it.Quantity)
		}
		if got := data[row+eventChestEnableOffset+j]; got != 1 {
			t.Errorf("slot %d: enable = %d, want 1", j, got)
		}
		if got := binary.BigEndian.Uint32(data[row+eventChestWeightOffset+j*chestSlotStride:]); got != wantWeight {
			t.Errorf("slot %d: weight bits = %#08x, want %#08x", j, got, wantWeight)
		}
	}
	// Unused slots keep the stock sentinel; the header is never touched.
	for j := len(items); j < chestSlotCount; j++ {
		if got := binary.BigEndian.Uint32(data[row+eventChestItemOffset+j*chestSlotStride:]); got != 10 {
			t.Errorf("slot %d: unused id = %d, want sentinel 10", j, got)
		}
		if got := data[row+eventChestQuantityOffset+j]; got != 0 {
			t.Errorf("slot %d: unused quantity = %d, want 0", j, got)
		}
		if got := data[row+eventChestEnableOffset+j]; got != 0 {
			t.Errorf("slot %d: unused enable = %d, want 0", j, got)
		}
		if got := binary.BigEndian.Uint32(data[row+eventChestWeightOffset+j*chestSlotStride:]); got != 0 {
			t.Errorf("slot %d: unused weight bits = %#08x, want 0", j, got)
		}
	}
	if !bytes.Equal(headerBefore, data[row:row+4]) {
		t.Error("setChestSlots touched the header bytes")
	}
}

// TestSetChestSlotsRejectsTruncatedRow pins the bounds check to the HIGHEST
// byte written - the weight of the last used slot. A row truncated between
// the item-id fields and the weight field used to slip past a check based on
// the id offset and then panic in the weight write; the check now guards the
// weight offset, so truncation is a clean error the caller logs and survives.
func TestSetChestSlotsRejectsTruncatedRow(t *testing.T) {
	dir := t.TempDir()
	// 0x34 bytes of row data: room for the id/quantity/enable writes of one
	// slot, but the weight field at +0x54 runs past the end.
	lotPath := writeSyntheticParam(t, dir, "lot.param", eventChestLotRow, 0x34)
	data, err := os.ReadFile(lotPath)
	if err != nil {
		t.Fatal(err)
	}
	items := []config.ChestItem{{Item: 222, Quantity: 1}}
	if err := setChestSlots(data, eventChestLotRow, items); err == nil {
		t.Error("truncated row accepted a one-item period; want a bounds error")
	}

	// Ten items must fit the stock row exactly (0x54+40 = 0x7C), and eleven
	// are refused by the count guard before any write.
	full := writeSyntheticParam(t, dir, "full.param", eventChestLotRow, 0x7C)
	fullData, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	ten := make([]config.ChestItem, chestSlotCount)
	for j := range ten {
		ten[j] = config.ChestItem{Item: uint64(100 + j), Quantity: 1}
	}
	if err := setChestSlots(fullData, eventChestLotRow, ten); err != nil {
		t.Errorf("ten items on a full row: %v", err)
	}
	if err := setChestSlots(fullData, eventChestLotRow, append(ten, config.ChestItem{Item: 999})); err == nil {
		t.Error("eleven items accepted; want the slot-count error")
	}
}

func TestEventChestPushesSkipsWhenNothingActive(t *testing.T) {
	dir := t.TempDir()
	lotPath := writeSyntheticParam(t, dir, "lot.param", eventChestLotRow, 0x7C)
	onlinePath := writeSyntheticParam(t, dir, "online.param", 0, eventChestThresholdOffset+2)

	svc, log, _ := testService(t)
	svc.cfg.EventChestLotParamFile = lotPath
	svc.cfg.EventChestOnlineEventFile = onlinePath

	// No schedule at all: the stock Soul Vessel world.
	if got := svc.eventChestPushes(log); got != nil {
		t.Fatalf("nil schedule pushed %d entries, want none", len(got))
	}

	// A schedule with no period active right now: still stock world. The param
	// files exist and are valid, so any push here would mean the lookup
	// ignored the clock.
	hour := time.Hour
	past := time.Now()
	svc.cfg.Schedule = &config.Schedule{Chest: config.ChestSection{Periods: []config.ChestPeriod{
		{Start: past.Add(-48 * hour), End: past.Add(-24 * hour),
			Items: []config.ChestItem{{Item: 111}}},
	}}}
	if got := svc.eventChestPushes(log); got != nil {
		t.Fatalf("inactive schedule pushed %d entries, want none", len(got))
	}
}

// The u16 halt is the ladder's runtime backstop. Config validation bounds the
// dates-mode ladder up front, but rotation thresholds grow with the cycle, so
// this stop is their only guard — and it must halt, never wrap.
func TestEventChestPushesHaltsAboveU16(t *testing.T) {
	dir := t.TempDir()
	lotPath := writeSyntheticParam(t, dir, "lot.param", eventChestLotRow, 0x7C)
	onlinePath := writeSyntheticParam(t, dir, "online.param", 0, eventChestThresholdOffset+2)

	svc, log, _ := testService(t)
	hour := time.Hour
	now := time.Now()
	svc.cfg.Schedule = &config.Schedule{Chest: config.ChestSection{Periods: []config.ChestPeriod{
		{Start: now.Add(-hour), End: now.Add(hour),
			Items: []config.ChestItem{{Item: 222}}},
	}}}
	svc.cfg.ScheduleMode = config.ScheduleModeDates
	svc.cfg.MajulaEventLockoutCounter = 0x10000 // past u16; validation would refuse this
	svc.cfg.EventChestLotParamFile = lotPath
	svc.cfg.EventChestOnlineEventFile = onlinePath

	if got := svc.eventChestPushes(log); got != nil {
		t.Fatalf("threshold over u16 pushed %d entries, want the halt", len(got))
	}
}
