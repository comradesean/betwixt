package game

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
	"time"

	"github.com/sstreight/dso/internal/config"
)

const (
	stockLotParam    = "../../../data/regpush/stock/ItemLotParam2_SvrEvent.param"
	stockOnlineParam = "../../../data/regpush/stock/OnlineEventParam.param"
)

// The two payloads are reconstructed in code from the table and layout in
// eventchestparam.go rather than edited from extracted stock files, and the
// client silently discards any push whose size differs from the resource it
// loaded. So the reconstruction has to be byte-exact, not merely structurally
// right, and these two tests pin it against the operator's extracted stock
// copies whenever data/regpush/stock/ is present: the lot table rebuilt with
// the stock chest row (the Torch the 2026-08-06 live claim handed over) and
// the online-event file at the stock threshold (zero) must equal the files the
// game shipped, byte for byte. A failure here means svrEventLotTable or one of
// the builders has drifted from the real files — a mis-transcribed row, a
// wrong offset, a weight that did not come across — and the push would be
// discarded on the console without a word.
func TestSvrEventLotParamMatchesStockFile(t *testing.T) {
	want := mustReadOrSkip(t, stockLotParam)
	got, err := buildSvrEventLotParam([]config.ChestItem{{Item: 60420000, Quantity: 1}})
	if err != nil {
		t.Fatalf("build stock lot param: %v", err)
	}
	requireSameBytes(t, got, want, "ItemLotParam2_SvrEvent.param")
}

func TestOnlineEventParamMatchesStockFile(t *testing.T) {
	want := mustReadOrSkip(t, stockOnlineParam)
	// Every calibration ever published carries a zero threshold: the reason
	// the chest never armed offline (see eventchest.go).
	got := buildOnlineEventParam(0)
	requireSameBytes(t, got, want, "OnlineEventParam.param")
}

// requireSameBytes reports the first difference with its offset: a
// byte-for-byte mismatch localizes a transcription bug to the exact field.
func requireSameBytes(t *testing.T, got, want []byte, what string) {
	t.Helper()
	if bytes.Equal(got, want) {
		return
	}
	if len(got) != len(want) {
		t.Errorf("%s: length %d, stock %d", what, len(got), len(want))
	}
	n := min(len(got), len(want))
	for i := range n {
		if got[i] != want[i] {
			t.Errorf("%s: first difference at 0x%04X: built %#02x, stock %#02x",
				what, i, got[i], want[i])
			return
		}
	}
}

func mustReadOrSkip(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		// data/regpush/stock/ holds the operator's extracted stock copies. Like
		// the rest of /data/ it is not in the repo; the drift tests skip without
		// it, and the builder tests below cover the layout everywhere else.
		t.Skipf("stock param not present: %v", err)
	}
	return b
}

// TestEventChestPayloadsKeepTheirSize guards the constraint that fails silently
// on the console: the client compares a pushed param's size against the loaded
// resource's and discards any mismatch without a word (0x770DE4).
//
// The builders allocate their own buffers, so the size can only change if the
// layout constants do — but the console would not tell us. So the invariant is
// asserted here where it is loud: the lot file is exactly the stock 4420 bytes
// and the online file exactly the stock 96, whatever the period carries and
// whatever threshold rides in it.
func TestEventChestPayloadsKeepTheirSize(t *testing.T) {
	one, err := buildSvrEventLotParam([]config.ChestItem{{Item: 60420000, Quantity: 1}})
	if err != nil {
		t.Fatalf("build one-item lot: %v", err)
	}
	ten := make([]config.ChestItem, chestSlotCount)
	for j := range ten {
		ten[j] = config.ChestItem{Item: uint64(100 + j), Quantity: 1}
	}
	full, err := buildSvrEventLotParam(ten)
	if err != nil {
		t.Fatalf("build ten-item lot: %v", err)
	}
	if len(one) != 4420 || len(full) != 4420 {
		t.Errorf("lot sizes = %d and %d, want the stock 4420 both ways",
			len(one), len(full))
	}
	if a, b := len(buildOnlineEventParam(0)), len(buildOnlineEventParam(0xFFFF)); a != 96 || b != 96 {
		t.Errorf("online event sizes = %d and %d, want the stock 96 both ways", a, b)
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
	if _, err := buildSvrEventLotParam(nil); err == nil {
		t.Error("zero items accepted; want an error")
	}
	eleven := make([]config.ChestItem, testSlotCount+1)
	if _, err := buildSvrEventLotParam(eleven); err == nil {
		t.Error("eleven items accepted; want an error")
	}
	one := []config.ChestItem{{Item: 60420000, Quantity: 1}}
	if _, err := buildSvrEventLotParam(one); err != nil {
		t.Errorf("one item rejected: %v", err)
	}
	ten := make([]config.ChestItem, testSlotCount)
	for j := range ten {
		ten[j] = config.ChestItem{Item: uint64(100 + j), Quantity: 1}
	}
	if _, err := buildSvrEventLotParam(ten); err != nil {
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
	buf, err := buildSvrEventLotParam(items)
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
	buf, err := buildSvrEventLotParam([]config.ChestItem{{Item: 60420000, Quantity: 1}})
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
// the row-size derivation the doc says every param must satisfy. The stock
// file is 4420 bytes: the 0x40 header, 32 index entries of 12 bytes, 32 rows
// of 124 bytes, and the four-byte zero string tail every nameOffset points at.
func TestBuildSvrEventLotParamHeaderAndIndex(t *testing.T) {
	const (
		stringsOff = 0x1140
		firstRow   = 0x1C0
		rowCount   = 32
		rowSize    = 124
		total      = 4420
	)

	buf, err := buildSvrEventLotParam([]config.ChestItem{{Item: 60420000, Quantity: 1}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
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
	if got := binary.BigEndian.Uint16(buf[0x08:]); got != 2 {
		t.Errorf("paramdefDataVersion = %d, want 2", got)
	}
	if got := int(binary.BigEndian.Uint16(buf[0x0A:])); got != rowCount {
		t.Fatalf("rowCount = %d, want %d", got, rowCount)
	}
	if len(svrEventLotTable) != rowCount {
		t.Fatalf("svrEventLotTable has %d rows, the stock file has %d",
			len(svrEventLotTable), rowCount)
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
	if got := binary.BigEndian.Uint32(buf[0x30:]); got != firstRow {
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
	for i, lot := range svrEventLotTable {
		e := 0x40 + i*12
		if got := binary.BigEndian.Uint32(buf[e:]); got != lot.id {
			t.Errorf("index %d: id = %d, want %d", i, got, lot.id)
		}
		if got := binary.BigEndian.Uint32(buf[e+4:]); got != uint32(firstRow+i*rowSize) {
			t.Errorf("index %d: dataOffset = %#04x, want %#04x", i, got, firstRow+i*rowSize)
		}
		if got := binary.BigEndian.Uint32(buf[e+8:]); got != stringsOff {
			t.Errorf("index %d: nameOffset = %#04x, want %#04x", i, got, stringsOff)
		}
	}

	// The four-byte zero string tail.
	for i := stringsOff; i < total; i++ {
		if buf[i] != 0 {
			t.Fatalf("string tail byte at %#04x = %#02x, want 0", i, buf[i])
		}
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
			svc.cfg.MajulaEventLockoutCounter = 1000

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
			// stock size, with the period's items in the chest row.
			lot := pushes[0].data
			if len(lot) != 4420 {
				t.Fatalf("lot payload = %d bytes, want the stock 4420", len(lot))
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
