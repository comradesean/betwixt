package game

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/sstreight/dso/internal/config"
)

// The builders were verified byte-for-byte against the stock params extracted
// from regulation_0101.bin and regulation_0114.bin on 2026-12-21. The stock
// files are not in the repo. What the test suite pins without them is
// everything the code controls: the layout constants, the header and index
// fields, the chest-row writes, the sentinel padding, the preserved stock rows,
// and the exact payload sizes the client requires. docs/game-data.md records
// how to re-extract the stock copies.

// TestEventChestPayloadsKeepTheirSize guards the constraint that fails silently
// on the console: the client compares a pushed param's size against the loaded
// resource's and discards any mismatch without a word (0x770DE4).
//
// The lot file must be exactly the stock size of the calibration the client
// loaded: 3876 bytes for 0101-0113, 4420 for 0114. The online file is the
// stock 96 bytes in every calibration, whatever threshold rides in it.
func TestEventChestPayloadsKeepTheirSize(t *testing.T) {
	ten := make([]config.ChestItem, chestSlotCount)
	for j := range ten {
		ten[j] = config.ChestItem{Item: uint64(100 + j), Quantity: 1}
	}
	for _, tc := range []struct {
		name  string
		table []svrEventLot
		want  int
	}{
		{"0101-0113", svrEventLotTable0101, 3876},
		{"0114", svrEventLotTable0114, 4420},
	} {
		t.Run(tc.name, func(t *testing.T) {
			one, err := buildSvrEventLotParam(tc.table, []config.ChestItem{{Item: 60420000, Quantity: 1}})
			if err != nil {
				t.Fatalf("build one-item lot: %v", err)
			}
			full, err := buildSvrEventLotParam(tc.table, ten)
			if err != nil {
				t.Fatalf("build ten-item lot: %v", err)
			}
			if len(one) != tc.want || len(full) != tc.want {
				t.Errorf("lot sizes = %d and %d, want the stock %d both ways",
					len(one), len(full), tc.want)
			}
		})
	}
	if a, b := len(buildOnlineEventParam(0)), len(buildOnlineEventParam(0xFFFF)); a != 96 || b != 96 {
		t.Errorf("online event sizes = %d and %d, want the stock 96 both ways", a, b)
	}
}

// The configured regulation version selects the lot table: 11500 is the
// current_version of a client on calibration 0114, and every lower version
// (10100 for calibration 0101) belongs to the 0101-0113 table.
func TestSvrEventLotTableForVersion(t *testing.T) {
	for _, tc := range []struct {
		version uint64
		rows    int
	}{
		{0, 28},
		{10100, 28},
		{11499, 28},
		{11500, 32},
	} {
		if got := len(svrEventLotTableFor(tc.version)); got != tc.rows {
			t.Errorf("version %d: table has %d rows, want %d", tc.version, got, tc.rows)
		}
	}
}

// Row-layout literals from docs/regulation-format.md sections 8.1 and 8.5,
// used by the builder, header and push tests below. Deliberately not the
// production constants: these tests anchor the constants against the
// documentation and the stock files, so they must not move when the production
// code does.
const (
	testSlotCount  = 10   // slots per ITEM_LOT_PARAM2 row (section 8.1)
	testSentinelID = 10   // the unused-slot id is 10, not 0 (section 8.1)
	testQtyOffset  = 0x04 // quantity byte of slot 0; slot j at +0x04+j
	testEnableOff  = 0x22 // enable flag of slot 0; slot j at +0x22+j
	testItemOffset = 0x2C // item id of slot 0 (u32be); slot j at +0x2C+4j
	testWeightOff  = 0x54 // weight of slot 0 (f32be); slot j at +0x54+4j
	testSlotStride = 4    // byte distance between consecutive slots' u32 fields
	testThrOffset  = 0x4E // OnlineEventParam threshold: row 0 at 0x4C plus 2
)

// The chest row has exactly ten slots. A period carrying zero or more than ten
// items cannot be written into it, and the builder must say so rather than
// silently dropping items or running past the row.
func TestBuildSvrEventLotParamItemCountBounds(t *testing.T) {
	if _, err := buildSvrEventLotParam(svrEventLotTable0114, nil); err == nil {
		t.Error("zero items accepted; want an error")
	}
	eleven := make([]config.ChestItem, testSlotCount+1)
	if _, err := buildSvrEventLotParam(svrEventLotTable0114, eleven); err == nil {
		t.Error("eleven items accepted; want an error")
	}
	one := []config.ChestItem{{Item: 60420000, Quantity: 1}}
	if _, err := buildSvrEventLotParam(svrEventLotTable0114, one); err != nil {
		t.Errorf("one item rejected: %v", err)
	}
	ten := make([]config.ChestItem, testSlotCount)
	for j := range ten {
		ten[j] = config.ChestItem{Item: uint64(100 + j), Quantity: 1}
	}
	if _, err := buildSvrEventLotParam(svrEventLotTable0114, ten); err != nil {
		t.Errorf("ten items rejected: %v", err)
	}
}

// TestBuildSvrEventLotParamWritesChestRowSlots pins the builder's full slot
// layout for the chest row: the push-level tests assert only slot 0's id and
// quantity, so a stride or offset regression in the per-slot loop would pass
// CI unnoticed. This drives the builder directly with a two-item period and
// checks id, quantity, enable flag and weight for every used slot, that the
// unused slots carry the stock sentinel, and that the stock chest contents
// (the Torch) are gone from every slot.
func TestBuildSvrEventLotParamWritesChestRowSlots(t *testing.T) {
	items := []config.ChestItem{
		{Item: 61100000, Quantity: 2},
		{Item: 61110000, Quantity: 3},
	}
	buf, err := buildSvrEventLotParam(svrEventLotTable0114, items)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	row := lotRowOffset(t, buf, eventChestLotRow)

	// The row keeps the stock chest row's header: 03 01, then the documented
	// zeros. Only the slots are rewritten.
	if got := buf[row : row+4]; !bytes.Equal(got, []byte{0x03, 0x01, 0x00, 0x00}) {
		t.Errorf("chest row header = % x, want 03 01 00 00", got)
	}

	wantWeight := math.Float32bits(1.0)
	for j, it := range items {
		if got := binary.BigEndian.Uint32(buf[row+testItemOffset+j*testSlotStride:]); got != uint32(it.Item) {
			t.Errorf("slot %d: item id = %d, want %d", j, got, it.Item)
		}
		if got := buf[row+testQtyOffset+j]; got != it.Quantity {
			t.Errorf("slot %d: quantity = %d, want %d", j, got, it.Quantity)
		}
		if got := buf[row+testEnableOff+j]; got != 1 {
			t.Errorf("slot %d: enable = %d, want 1", j, got)
		}
		if got := binary.BigEndian.Uint32(buf[row+testWeightOff+j*testSlotStride:]); got != wantWeight {
			t.Errorf("slot %d: weight bits = %#08x, want %#08x", j, got, wantWeight)
		}
	}
	checkSentinelSlots(t, buf, row, len(items))
}

// TestBuildSvrEventLotParamKeepsStockRows spot-checks rows the chest write must
// not touch, against the values docs/regulation-format.md section 8.1 documents
// independently of the table: lot 11280's titanite weights, and the soul lot
// 90000000's shape section 8.1 flags as unresolved — three item slots but four
// non-zero weights, the sentinel id in the fourth slot, and enable flags zero
// despite non-zero quantities. The table records the stock as shipped; these
// tests pin that the builder writes it back out.
func TestBuildSvrEventLotParamKeepsStockRows(t *testing.T) {
	buf, err := buildSvrEventLotParam(svrEventLotTable0114, []config.ChestItem{{Item: 60420000, Quantity: 1}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	t.Run("11280 weighted titanite lot", func(t *testing.T) {
		row := lotRowOffset(t, buf, 11280)
		if got := buf[row : row+4]; !bytes.Equal(got, []byte{0x00, 0x01, 0x00, 0x00}) {
			t.Errorf("row header = % x, want 00 01 00 00", got)
		}
		want := []struct {
			id     uint32
			weight float32
		}{
			{60980000, 90}, // Titanite Chunk
			{60990000, 5},  // Titanite Slab
			{61000000, 3},  // Twinkling Titanite
			{61030000, 2},  // Petrified Dragon Bone
		}
		for j, w := range want {
			if got := binary.BigEndian.Uint32(buf[row+testItemOffset+j*testSlotStride:]); got != w.id {
				t.Errorf("slot %d: item id = %d, want %d", j, got, w.id)
			}
			if got := buf[row+testQtyOffset+j]; got != 1 {
				t.Errorf("slot %d: quantity = %d, want 1", j, got)
			}
			if got := buf[row+testEnableOff+j]; got != 1 {
				t.Errorf("slot %d: enable = %d, want 1", j, got)
			}
			wantBits := math.Float32bits(w.weight)
			if got := binary.BigEndian.Uint32(buf[row+testWeightOff+j*testSlotStride:]); got != wantBits {
				t.Errorf("slot %d: weight bits = %#08x, want %#08x (%g)", j, got, wantBits, w.weight)
			}
		}
		checkSentinelSlots(t, buf, row, len(want))
	})

	t.Run("90000000 soul lot", func(t *testing.T) {
		row := lotRowOffset(t, buf, 90000000)
		if got := buf[row : row+4]; !bytes.Equal(got, []byte{0x00, 0x03, 0x00, 0x00}) {
			t.Errorf("row header = % x, want 00 03 00 00", got)
		}
		want := []struct {
			id     uint32
			qty    uint8
			weight float32
		}{
			{1000000, 10, 100},
			{1000000, 20, 0.25},
			{1000000, 30, 0.25},
			{testSentinelID, 0, 0.25},
		}
		for j, w := range want {
			if got := binary.BigEndian.Uint32(buf[row+testItemOffset+j*testSlotStride:]); got != w.id {
				t.Errorf("slot %d: item id = %d, want %d", j, got, w.id)
			}
			if got := buf[row+testQtyOffset+j]; got != w.qty {
				t.Errorf("slot %d: quantity = %d, want %d", j, got, w.qty)
			}
			// The enable flags are zero despite the non-zero quantities —
			// recorded as shipped; the 1:1 reading of the format does not
			// predict it (section 8.1's open caveat).
			if got := buf[row+testEnableOff+j]; got != 0 {
				t.Errorf("slot %d: enable = %d, want 0", j, got)
			}
			wantBits := math.Float32bits(w.weight)
			if got := binary.BigEndian.Uint32(buf[row+testWeightOff+j*testSlotStride:]); got != wantBits {
				t.Errorf("slot %d: weight bits = %#08x, want %#08x", j, got, wantBits)
			}
		}
		checkSentinelSlots(t, buf, row, len(want))
	})

	t.Run("row 0 empty placeholder", func(t *testing.T) {
		row := lotRowOffset(t, buf, 0)
		if got := buf[row : row+4]; !bytes.Equal(got, []byte{0x00, 0x01, 0x00, 0x00}) {
			t.Errorf("row header = % x, want 00 01 00 00", got)
		}
		checkSentinelSlots(t, buf, row, 0)
	})
}

// TestBuildSvrEventLotParamHeaderAndIndex pins the PARAM header and row index
// of the built lot file against docs/regulation-format.md section 8, including
// the row-size derivation the doc says every param must satisfy. Each stock
// file is the 0x40 header, one 12-byte index entry per row, 124-byte rows, and
// the four-byte zero string tail every nameOffset points at: 28 rows and 3876
// bytes for 0101-0113, 32 rows and 4420 bytes for 0114.
func TestBuildSvrEventLotParamHeaderAndIndex(t *testing.T) {
	const rowSize = 124
	for _, tc := range []struct {
		name       string
		table      []svrEventLot
		stringsOff int
		firstRow   int
		rowCount   int
		total      int
	}{
		{"0101-0113", svrEventLotTable0101, 0xF20, 0x190, 28, 3876},
		{"0114", svrEventLotTable0114, 0x1140, 0x1C0, 32, 4420},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stringsOff, firstRow, rowCount, total := tc.stringsOff, tc.firstRow, tc.rowCount, tc.total
			buf, err := buildSvrEventLotParam(tc.table, []config.ChestItem{{Item: 60420000, Quantity: 1}})
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			if len(buf) != total {
				t.Fatalf("built length = %d, want the stock %d", len(buf), total)
			}
			if got := binary.BigEndian.Uint32(buf[0x00:]); got != uint32(stringsOff) {
				t.Errorf("stringsOffset = %#04x, want %#04x", got, stringsOff)
			}
			if got := binary.BigEndian.Uint16(buf[0x04:]); got != 0 {
				t.Errorf("+0x04 = %d, want the documented zero", got)
			}
			if got := binary.BigEndian.Uint16(buf[0x06:]); got != 0 {
				t.Errorf("flag = %d, want 0", got)
			}
			if got := binary.BigEndian.Uint16(buf[0x08:]); got != 2 {
				t.Errorf("paramdefDataVersion = %d, want 2", got)
			}
			if got := int(binary.BigEndian.Uint16(buf[0x0A:])); got != rowCount {
				t.Fatalf("rowCount = %d, want %d", got, rowCount)
			}
			if len(tc.table) != rowCount {
				t.Fatalf("table has %d rows, the stock file has %d", len(tc.table), rowCount)
			}

			// The type name is NUL-terminated and space-padded to 0x2C.
			if got := string(buf[0x0C:0x1B]); got != "ITEM_LOT_PARAM2" {
				t.Errorf("paramType = %q, want ITEM_LOT_PARAM2", got)
			}
			if buf[0x1B] != 0 {
				t.Errorf("paramType terminator at 0x1B = %#02x, want NUL", buf[0x1B])
			}
			for i := 0x1C; i < 0x2C; i++ {
				if buf[i] != ' ' {
					t.Fatalf("paramType padding at %#02x = %q, want space", i, buf[i])
				}
			}
			if got := buf[0x2C:0x30]; !bytes.Equal(got, []byte{0xFF, 0x03, 0x01, 0xFF}) {
				t.Errorf("magic = % x, want ff 03 01 ff", got)
			}
			if got := binary.BigEndian.Uint32(buf[0x30:]); got != uint32(firstRow) {
				t.Errorf("firstRowDataOffset = %#04x, want %#04x", got, firstRow)
			}
			for i := 0x34; i < 0x40; i++ {
				if buf[i] != 0 {
					t.Fatalf("reserved byte at %#02x = %#02x, want 0", i, buf[i])
				}
			}

			// The derivation section 8 says every param must satisfy.
			if (stringsOff-firstRow)/rowCount != rowSize {
				t.Errorf("derived row size = %d, want %d", (stringsOff-firstRow)/rowCount, rowSize)
			}
			if firstRow+rowCount*rowSize != stringsOff {
				t.Error("firstRowDataOffset + rowCount*rowSize != stringsOffset")
			}

			// Index: one (id, dataOffset, nameOffset) triple per table row.
			for i, lot := range tc.table {
				e := 0x40 + i*12
				if got := binary.BigEndian.Uint32(buf[e:]); got != lot.id {
					t.Errorf("index %d: id = %d, want %d", i, got, lot.id)
				}
				if got := binary.BigEndian.Uint32(buf[e+4:]); got != uint32(firstRow+i*rowSize) {
					t.Errorf("index %d: dataOffset = %#04x, want %#04x", i, got, firstRow+i*rowSize)
				}
				if got := binary.BigEndian.Uint32(buf[e+8:]); got != uint32(stringsOff) {
					t.Errorf("index %d: nameOffset = %#04x, want %#04x", i, got, stringsOff)
				}
			}

			// The four-byte zero string tail.
			for i := stringsOff; i < total; i++ {
				if buf[i] != 0 {
					t.Fatalf("string tail byte at %#04x = %#02x, want 0", i, buf[i])
				}
			}
		})
	}
}

// TestBuildOnlineEventParamLayout pins the ONLINE_EVENT_PARAM reconstruction
// against docs/regulation-format.md sections 8 and 8.5: one row, the threshold
// as the u16 at row+2 (the arm method at 0x58E360 reads it there), everything
// else zero — including the twelve reserved bytes at +0x34 and the four-byte
// string tail. The threshold is deliberately non-zero here so the layout test
// also proves the write lands at the documented offset; the zero case is the
// stock file the drift test pins.
func TestBuildOnlineEventParamLayout(t *testing.T) {
	const (
		threshold  = 0x1234
		stringsOff = 0x5C
		firstRow   = 0x4C
		total      = 96
	)

	buf := buildOnlineEventParam(threshold)

	if len(buf) != total {
		t.Fatalf("built length = %d, want the stock %d", len(buf), total)
	}
	if got := binary.BigEndian.Uint32(buf[0x00:]); got != stringsOff {
		t.Errorf("stringsOffset = %#04x, want %#04x", got, stringsOff)
	}
	if got := binary.BigEndian.Uint16(buf[0x04:]); got != 0 {
		t.Errorf("+0x04 = %d, want the documented zero", got)
	}
	if got := binary.BigEndian.Uint16(buf[0x06:]); got != 0 {
		t.Errorf("flag = %d, want 0", got)
	}
	if got := binary.BigEndian.Uint16(buf[0x08:]); got != 4 {
		t.Errorf("paramdefDataVersion = %d, want 4", got)
	}
	if got := int(binary.BigEndian.Uint16(buf[0x0A:])); got != 1 {
		t.Errorf("rowCount = %d, want 1", got)
	}
	if got := string(buf[0x0C:0x1E]); got != "ONLINE_EVENT_PARAM" {
		t.Errorf("paramType = %q, want ONLINE_EVENT_PARAM", got)
	}
	if buf[0x1E] != 0 {
		t.Errorf("paramType terminator at 0x1E = %#02x, want NUL", buf[0x1E])
	}
	for i := 0x1F; i < 0x2C; i++ {
		if buf[i] != ' ' {
			t.Fatalf("paramType padding at %#02x = %q, want space", i, buf[i])
		}
	}
	if got := buf[0x2C:0x30]; !bytes.Equal(got, []byte{0xFF, 0x03, 0x01, 0xFF}) {
		t.Errorf("magic = % x, want ff 03 01 ff", got)
	}
	if got := binary.BigEndian.Uint32(buf[0x30:]); got != firstRow {
		t.Errorf("firstRowDataOffset = %#04x, want %#04x", got, firstRow)
	}
	for i := 0x34; i < 0x40; i++ {
		if buf[i] != 0 {
			t.Fatalf("reserved byte at %#02x = %#02x, want 0", i, buf[i])
		}
	}

	// Index: the single row, id 0.
	if got := binary.BigEndian.Uint32(buf[0x40:]); got != 0 {
		t.Errorf("index id = %d, want 0", got)
	}
	if got := binary.BigEndian.Uint32(buf[0x44:]); got != firstRow {
		t.Errorf("index dataOffset = %#04x, want %#04x", got, firstRow)
	}
	if got := binary.BigEndian.Uint32(buf[0x48:]); got != stringsOff {
		t.Errorf("index nameOffset = %#04x, want %#04x", got, stringsOff)
	}

	// The row: the threshold and nothing else.
	if got := binary.BigEndian.Uint16(buf[testThrOffset:]); got != threshold {
		t.Errorf("threshold at %#04x = %d, want %#04x", testThrOffset, got, threshold)
	}
	for i := firstRow; i < firstRow+16; i++ {
		if i >= testThrOffset && i < testThrOffset+2 {
			continue
		}
		if buf[i] != 0 {
			t.Errorf("row byte at %#04x = %#02x, want 0 (the stock row is all zero)", i, buf[i])
		}
	}

	// The string tail.
	for i := stringsOff; i < total; i++ {
		if buf[i] != 0 {
			t.Fatalf("string tail byte at %#04x = %#02x, want 0", i, buf[i])
		}
	}
}

// checkSentinelSlots verifies every slot from first on carries the stock
// unused-slot shape: sentinel id, zero quantity, enable and weight.
func checkSentinelSlots(t *testing.T, buf []byte, row, first int) {
	t.Helper()
	for j := first; j < testSlotCount; j++ {
		if got := binary.BigEndian.Uint32(buf[row+testItemOffset+j*testSlotStride:]); got != testSentinelID {
			t.Errorf("slot %d: id = %d, want sentinel %d", j, got, testSentinelID)
		}
		if got := buf[row+testQtyOffset+j]; got != 0 {
			t.Errorf("slot %d: quantity = %d, want 0", j, got)
		}
		if got := buf[row+testEnableOff+j]; got != 0 {
			t.Errorf("slot %d: enable = %d, want 0", j, got)
		}
		if got := binary.BigEndian.Uint32(buf[row+testWeightOff+j*testSlotStride:]); got != 0 {
			t.Errorf("slot %d: weight bits = %#08x, want 0", j, got)
		}
	}
}

// lotRowOffset reads a row's data offset back out of a built file's own index,
// the way a param consumer would: rowCount from the header at +0x0A, then the
// (id, dataOffset, nameOffset) triples from +0x40. Going through the index
// keeps the row tests honest about the index as well as the rows.
func lotRowOffset(t *testing.T, buf []byte, id uint32) int {
	t.Helper()
	rowCount := int(binary.BigEndian.Uint16(buf[0x0A:]))
	for i := range rowCount {
		e := 0x40 + i*12
		if binary.BigEndian.Uint32(buf[e:]) == id {
			return int(binary.BigEndian.Uint32(buf[e+4:]))
		}
	}
	t.Fatalf("row id %d not present in the built index", id)
	return 0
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

// The push path, end to end and without any stock files: eventChestPushes
// drives the same builders the drift tests pin above, so the payloads are
// reconstructed in code. What the tests below check is the selection and
// threshold wiring around the builders — which period's items land in the
// chest row, which threshold rides the online file, in which order, and that
// nothing is pushed when nothing is active.

func TestEventChestPushesSelectActivePeriod(t *testing.T) {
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
		version     uint64
		wantLotLen  int
		wantItem    uint32
		wantQty     uint8
		wantThresh  uint16
	}{
		{
			name:       "dates mode picks the literal window",
			mode:       config.ScheduleModeDates,
			version:    11500,
			wantLotLen: 4420,
			wantItem:   222,
			wantQty:    3,
			wantThresh: 1001, // counter 1000 + ordinal 1
		},
		{
			name:        "rotation mode warps against the anchor",
			mode:        config.ScheduleModeRotation,
			replayStart: now.Add(-144 * hour).Format(time.RFC3339),
			version:     11500,
			wantLotLen:  4420,
			// cycleLength 96h, elapsed 144h: cycle 1, pos 48h — the middle
			// period again, but the threshold carries the cycle term.
			wantItem:   222,
			wantQty:    3,
			wantThresh: uint16(1000 + 1*3 + 1),
		},
		{
			name:       "calibration 0101 client gets the 3876-byte table",
			mode:       config.ScheduleModeDates,
			version:    10100,
			wantLotLen: 3876,
			wantItem:   222,
			wantQty:    3,
			wantThresh: 1001,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, log, _ := testService(t)
			svc.cfg.Schedule = &config.Schedule{Chest: config.ChestSection{Periods: periods}}
			svc.cfg.ScheduleMode = tc.mode
			svc.cfg.ScheduleReplayStart = tc.replayStart
			svc.cfg.MajulaEventLockoutCounter = 1000
			svc.cfg.RegulationPushVersionRequired = tc.version

			// Through the source table, so the entries carry their feature
			// names. The chest is the only source that contributes: the
			// default config has no regulation push file and the schedule has
			// no obelisk states.
			pushes := svc.loginResourcePushes(log)
			if len(pushes) != 2 {
				t.Fatalf("got %d pushes, want 2 (lot, then arm)", len(pushes))
			}
			// The lot goes first so that if only one lands, the chest stays
			// shut rather than opening on the wrong prize.
			if key := pushes[0].feature + ":" + pushes[0].path; key != "event_chest:"+svrEventLotParamName {
				t.Fatalf("push 0 = %q, want the lot first", key)
			}
			if key := pushes[1].feature + ":" + pushes[1].path; key != "event_chest:"+onlineEventParamName {
				t.Fatalf("push 1 = %q, want the arm second", key)
			}

			// The lot payload is the reconstructed stock table at the exact
			// stock size of the client's calibration, with the period's items
			// in the chest row.
			lot := pushes[0].data
			if len(lot) != tc.wantLotLen {
				t.Fatalf("lot payload = %d bytes, want the stock %d", len(lot), tc.wantLotLen)
			}
			row := lotRowOffset(t, lot, eventChestLotRow)
			if item := binary.BigEndian.Uint32(lot[row+testItemOffset:]); item != tc.wantItem {
				t.Errorf("item = %d, want %d", item, tc.wantItem)
			}
			if qty := lot[row+testQtyOffset]; qty != tc.wantQty {
				t.Errorf("quantity = %d, want %d", qty, tc.wantQty)
			}
			if got := lot[row+testEnableOff]; got != 1 {
				t.Errorf("enable = %d, want 1", got)
			}
			if bits := binary.BigEndian.Uint32(lot[row+testWeightOff:]); bits != math.Float32bits(1.0) {
				t.Errorf("weight bits = %#08x, want %#08x (1.0)", bits, math.Float32bits(1.0))
			}
			// The period carries one item, so every slot after it is sentinel.
			checkSentinelSlots(t, lot, row, 1)

			// The online payload carries the ladder's threshold at row+2.
			online := pushes[1].data
			if len(online) != 96 {
				t.Fatalf("online payload = %d bytes, want the stock 96", len(online))
			}
			if thresh := binary.BigEndian.Uint16(online[testThrOffset:]); thresh != tc.wantThresh {
				t.Errorf("threshold = %d, want %d", thresh, tc.wantThresh)
			}
		})
	}
}

func TestEventChestPushesSkipsWhenNothingActive(t *testing.T) {
	svc, log, _ := testService(t)

	// No schedule at all: the stock Soul Vessel world.
	if got := svc.eventChestPushes(log); got != nil {
		t.Fatalf("nil schedule pushed %d entries, want none", len(got))
	}

	// A schedule with no period active right now: still stock world. The
	// builders need no files, so any push here would mean the lookup ignored
	// the clock.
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
	svc, log, _ := testService(t)
	hour := time.Hour
	now := time.Now()
	svc.cfg.Schedule = &config.Schedule{Chest: config.ChestSection{Periods: []config.ChestPeriod{
		{Start: now.Add(-hour), End: now.Add(hour),
			Items: []config.ChestItem{{Item: 222}}},
	}}}
	svc.cfg.ScheduleMode = config.ScheduleModeDates
	svc.cfg.MajulaEventLockoutCounter = 0x10000 // past u16; validation would refuse this

	if got := svc.eventChestPushes(log); got != nil {
		t.Fatalf("threshold over u16 pushed %d entries, want the halt", len(got))
	}
}
