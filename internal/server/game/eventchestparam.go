package game

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/sstreight/dso/internal/config"
)

// The two PARAM payloads the event chest pushes are reconstructed here in code
// rather than read from extracted game files. The client compares a pushed
// param's size against the loaded resource's and discards any mismatch
// without a word (0x770DE4), and it reads the table's other rows, so both
// payloads must be complete, exact-size PARAM files.
//
// The layout is documented in docs/regulation-format.md section 8 (header and
// row index) with the row contents in sections 8.1 (ITEM_LOT_PARAM2) and 8.5
// (ONLINE_EVENT_PARAM).
//
// ItemLotParam2_SvrEvent has two stock shapes, so the lot payload is built
// from the table that matches the client's loaded calibration:
//
//   - Calibrations 0101 through 0113: 28 rows, 3876 bytes. All nine files
//     carry a byte-identical table.
//   - Calibration 0114: 32 rows, 4420 bytes. It adds rows 11250, 11260,
//     11270 and 11280 and adds slots to 11030, 11180, 11190, 11200 and 11220.
//
// A 4420-byte lot pushed to a client on calibration 0101 is discarded by the
// size check, while the 96-byte OnlineEventParam is the same size in every
// calibration and lands. On 2026-12-21 that combination armed the chest and
// paid out the stock Torch instead of the scheduled prize. OnlineEventParam
// needs no per-calibration table.
//
// Both tables were verified byte-for-byte against regulation_0101.bin and
// regulation_0114.bin extracted with tools/calibration/calibration.py and
// tools/gamedata/regparam.py on 2026-12-21, with the chest row at its stock
// Torch. The stock files are not in the repo, so the test suite pins the
// layout, the header and index fields, and the exact payload sizes instead.
// docs/game-data.md records how to re-extract them.

const (
	// svrEventLotRowSize is the ITEM_LOT_PARAM2 row size: ten slots of
	// quantity/enable/id/weight fields, docs/regulation-format.md section 8.1.
	svrEventLotRowSize = 124

	// onlineEventRowSize is the ONLINE_EVENT_PARAM row size, section 8.5.
	onlineEventRowSize = 16

	// paramStringsTail is the four-byte zero block every row's nameOffset
	// points at in both stock files; the block itself is unused.
	paramStringsTail = 4

	// lotUnusedSlot is the item id an unused lot slot ships with; the
	// sentinel, not zero (section 8.1).
	lotUnusedSlot = 10

	// svrEventLotParamVersion and onlineEventParamVersion are the paramdef
	// data versions carried in the two stock files' headers (section 8).
	svrEventLotParamVersion = 2
	onlineEventParamVersion = 4
)

// svrEventLotSlot is one item slot of a lot row: the quantity byte, enable
// flag, item id and weight of section 8.1's layout. Slots are recorded exactly
// as they ship - the soul lots carry the sentinel id in their fourth slot with
// a non-zero weight, and their enable flags are zero despite non-zero
// quantities, which the 1:1 reading of the format does not predict.
type svrEventLotSlot struct {
	item   uint32
	qty    uint8
	weight float32
	enable uint8
}

// svrEventLot is one row of the server-event lot table. header holds the two
// class bytes at +0x00 (bytes 2-3 are zero in every stock row); slots lists
// the row's slots in order, and the builder pads the remainder with the
// sentinel.
type svrEventLot struct {
	id     uint32
	header [2]byte
	slots  []svrEventLotSlot
}

// regulationVersion0114 is the holder current_version a client reports with
// calibration 0114 loaded (shown as "Calibrations 1.15" in the game's menu).
// Every lower version belongs to calibrations 0101-0113, whose lot table is
// svrEventLotTable0101. The value comes from DSO_REGULATION_PUSH_VERSION_REQUIRED,
// which must already equal the client's current_version for any 0x038B push
// to apply.
const regulationVersion0114 = 11500

// svrEventLotTableFor returns the stock ItemLotParam2_SvrEvent table for the
// calibration identified by the configured regulation version. The pushed lot
// must match the loaded table's size exactly or the client discards it.
func svrEventLotTableFor(regulationVersion uint64) []svrEventLot {
	if regulationVersion >= regulationVersion0114 {
		return svrEventLotTable0114
	}
	return svrEventLotTable0101
}

// svrEventLotTable0101 is the stock ItemLotParam2_SvrEvent table shipped in
// calibrations 0101 through 0113 (28 rows, 3876 bytes). Same row order as the
// 0114 table, without rows 11250-11280, and with one slot each in 11030,
// 11180, 11190, 11200 and 11220.
var svrEventLotTable0101 = []svrEventLot{
	{id: 0, header: [2]byte{0x00, 0x01}},
	{id: 11000, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62150000, qty: 1, weight: 1, enable: 1}}},
	{id: 11010, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60536000, qty: 1, weight: 1, enable: 1}}},
	{id: 11020, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62130000, qty: 1, weight: 1, enable: 1}}},
	{id: 11030, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60527000, qty: 1, weight: 1, enable: 1}}},
	{id: 11050, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62100000, qty: 1, weight: 1, enable: 1}}},
	{id: 11060, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62120000, qty: 1, weight: 1, enable: 1}}},
	{id: 11070, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 50880000, qty: 1, weight: 1, enable: 1}}},
	{id: 11080, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 50880000, qty: 1, weight: 1, enable: 1}}},
	{id: 11090, header: [2]byte{0x03, 0x01}},
	{id: 11100, header: [2]byte{0x03, 0x01}},
	{id: 11110, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62100000, qty: 1, weight: 1, enable: 1}}},
	{id: 11120, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62100000, qty: 1, weight: 1, enable: 1}}},
	{id: 11130, header: [2]byte{0x03, 0x01}},
	{id: 11140, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11150, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11160, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11170, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11180, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60980000, qty: 1, weight: 1, enable: 1}}},
	{id: 11190, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60536000, qty: 1, weight: 1, enable: 1}}},
	{id: 11200, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60536000, qty: 1, weight: 1, enable: 1}}},
	{id: 11210, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62130000, qty: 1, weight: 1, enable: 1}}},
	{id: 11220, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60527000, qty: 1, weight: 1, enable: 1}}},
	{id: 11230, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62050000, qty: 1, weight: 1, enable: 1}}},
	{id: 11240, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62060000, qty: 1, weight: 1, enable: 1}}},
	// The chest's own row: stock Torch, overwritten per schedule.
	{id: eventChestLotRow, header: [2]byte{0x03, 0x01},
		slots: []svrEventLotSlot{{item: 60420000, qty: 1, weight: 1, enable: 1}}},
	{id: 90000000, header: [2]byte{0x00, 0x03}, slots: []svrEventLotSlot{
		{item: 1000000, qty: 10, weight: 100, enable: 0},
		{item: 1000000, qty: 20, weight: 0.25, enable: 0},
		{item: 1000000, qty: 30, weight: 0.25, enable: 0},
		{item: lotUnusedSlot, qty: 0, weight: 0.25, enable: 0},
	}},
	{id: 90000001, header: [2]byte{0x03, 0x03}, slots: []svrEventLotSlot{
		{item: 2610000, qty: 10, weight: 100, enable: 0},
		{item: 2610000, qty: 20, weight: 0.25, enable: 0},
		{item: 2610000, qty: 30, weight: 0.25, enable: 0},
		{item: lotUnusedSlot, qty: 0, weight: 0.25, enable: 0},
	}},
}

// svrEventLotTable0114 is the stock ItemLotParam2_SvrEvent table shipped in
// calibration 0114 (32 rows, 4420 bytes): the event-reward lots (11xxx), the
// chest's own row, and the two soul lots. Row 0 is an empty placeholder the
// client ships; 11090, 11100 and 11130 are empty too. The chest row's slots
// are overwritten from the schedule at build time.
var svrEventLotTable0114 = []svrEventLot{
	{id: 0, header: [2]byte{0x00, 0x01}},
	{id: 11000, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62150000, qty: 1, weight: 1, enable: 1}}},
	{id: 11010, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60536000, qty: 1, weight: 1, enable: 1}}},
	{id: 11020, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62130000, qty: 1, weight: 1, enable: 1}}},
	{id: 11030, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{
		{item: 60527000, qty: 1, weight: 1, enable: 1},
		{item: 60151000, qty: 1, weight: 1, enable: 1},
	}},
	{id: 11050, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62100000, qty: 1, weight: 1, enable: 1}}},
	{id: 11060, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62120000, qty: 1, weight: 1, enable: 1}}},
	{id: 11070, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 50880000, qty: 1, weight: 1, enable: 1}}},
	{id: 11080, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 50880000, qty: 1, weight: 1, enable: 1}}},
	{id: 11090, header: [2]byte{0x03, 0x01}},
	{id: 11100, header: [2]byte{0x03, 0x01}},
	{id: 11110, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62100000, qty: 1, weight: 1, enable: 1}}},
	{id: 11120, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62100000, qty: 1, weight: 1, enable: 1}}},
	{id: 11130, header: [2]byte{0x03, 0x01}},
	{id: 11140, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11150, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11160, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11170, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62110000, qty: 1, weight: 1, enable: 1}}},
	{id: 11180, header: [2]byte{0x00, 0x01}, slots: []svrEventLotSlot{
		{item: 60980000, qty: 1, weight: 90, enable: 1},
		{item: 60990000, qty: 1, weight: 5, enable: 1},
		{item: 61000000, qty: 1, weight: 3, enable: 1},
		{item: 61030000, qty: 1, weight: 2, enable: 1},
	}},
	{id: 11190, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{
		{item: 60536000, qty: 1, weight: 1, enable: 1},
		{item: 50880000, qty: 1, weight: 1, enable: 1},
	}},
	{id: 11200, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{
		{item: 60536000, qty: 1, weight: 1, enable: 1},
		{item: 50880000, qty: 1, weight: 1, enable: 1},
	}},
	{id: 11210, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62130000, qty: 1, weight: 1, enable: 1}}},
	{id: 11220, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{
		{item: 60527000, qty: 1, weight: 1, enable: 1},
		{item: 60151000, qty: 1, weight: 1, enable: 1},
	}},
	{id: 11230, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62050000, qty: 1, weight: 1, enable: 1}}},
	{id: 11240, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 62060000, qty: 1, weight: 1, enable: 1}}},
	{id: 11250, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60151000, qty: 1, weight: 1, enable: 1}}},
	{id: 11260, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60151000, qty: 1, weight: 1, enable: 1}}},
	{id: 11270, header: [2]byte{0x03, 0x01}, slots: []svrEventLotSlot{{item: 60151000, qty: 1, weight: 1, enable: 1}}},
	{id: 11280, header: [2]byte{0x00, 0x01}, slots: []svrEventLotSlot{
		{item: 60980000, qty: 1, weight: 90, enable: 1},
		{item: 60990000, qty: 1, weight: 5, enable: 1},
		{item: 61000000, qty: 1, weight: 3, enable: 1},
		{item: 61030000, qty: 1, weight: 2, enable: 1},
	}},
	// The chest's own row: stock Torch, overwritten per schedule.
	{id: eventChestLotRow, header: [2]byte{0x03, 0x01},
		slots: []svrEventLotSlot{{item: 60420000, qty: 1, weight: 1, enable: 1}}},
	{id: 90000000, header: [2]byte{0x00, 0x03}, slots: []svrEventLotSlot{
		{item: 1000000, qty: 10, weight: 100, enable: 0},
		{item: 1000000, qty: 20, weight: 0.25, enable: 0},
		{item: 1000000, qty: 30, weight: 0.25, enable: 0},
		{item: lotUnusedSlot, qty: 0, weight: 0.25, enable: 0},
	}},
	{id: 90000001, header: [2]byte{0x03, 0x03}, slots: []svrEventLotSlot{
		{item: 2610000, qty: 10, weight: 100, enable: 0},
		{item: 2610000, qty: 20, weight: 0.25, enable: 0},
		{item: 2610000, qty: 30, weight: 0.25, enable: 0},
		{item: lotUnusedSlot, qty: 0, weight: 0.25, enable: 0},
	}},
}

// buildSvrEventLotParam reconstructs the whole ItemLotParam2_SvrEvent.param
// payload from one stock table: header, row index, every stock row, and the
// trailing string block. The period's items are written into the chest row's
// slots (quantity, enable 1, weight 1.0, id); the remaining slots carry the
// stock sentinel.
func buildSvrEventLotParam(table []svrEventLot, items []config.ChestItem) ([]byte, error) {
	if len(items) == 0 || len(items) > chestSlotCount {
		return nil, fmt.Errorf("period carries %d items, want 1..%d", len(items), chestSlotCount)
	}
	rowCount := len(table)
	firstRow := 0x40 + rowCount*12
	stringsOff := firstRow + rowCount*svrEventLotRowSize
	buf := make([]byte, stringsOff+paramStringsTail)

	writeParamHeader(buf, "ITEM_LOT_PARAM2", svrEventLotParamVersion, rowCount, firstRow, stringsOff)
	for i, lot := range table {
		e := 0x40 + i*12
		binary.BigEndian.PutUint32(buf[e:], lot.id)
		binary.BigEndian.PutUint32(buf[e+4:], uint32(firstRow+i*svrEventLotRowSize))
		binary.BigEndian.PutUint32(buf[e+8:], uint32(stringsOff))
		writeLotRow(buf[firstRow+i*svrEventLotRowSize:], lot, items)
	}
	return buf, nil
}

// writeLotRow lays one table row into the buffer. The chest row's slots come
// from the schedule; every other row ships its recorded slots, padded to ten
// with the sentinel.
func writeLotRow(row []byte, lot svrEventLot, items []config.ChestItem) {
	row[0], row[1] = lot.header[0], lot.header[1]
	slots := lot.slots
	if lot.id == eventChestLotRow {
		slots = make([]svrEventLotSlot, len(items))
		for j, it := range items {
			slots[j] = svrEventLotSlot{item: uint32(it.Item), qty: it.Quantity, weight: 1, enable: 1}
		}
	}
	for j := range chestSlotCount {
		var s svrEventLotSlot
		if j < len(slots) {
			s = slots[j]
		} else {
			s = svrEventLotSlot{item: lotUnusedSlot}
		}
		row[eventChestQuantityOffset+j] = s.qty
		row[eventChestEnableOffset+j] = s.enable
		binary.BigEndian.PutUint32(row[eventChestItemOffset+j*chestSlotStride:], s.item)
		binary.BigEndian.PutUint32(row[eventChestWeightOffset+j*chestSlotStride:],
			math.Float32bits(s.weight))
	}
}

// buildOnlineEventParam reconstructs OnlineEventParam.param: one row of
// sixteen bytes, zero in every calibration ever published (section 8.5), with
// the claim threshold as the u16 at +2. The chest arms when the client's
// per-object counter is below this value, and a successful claim writes the
// threshold into the counter, so each new higher threshold reopens the chest
// exactly once.
func buildOnlineEventParam(threshold uint16) []byte {
	rowCount := 1
	firstRow := 0x40 + rowCount*12
	stringsOff := firstRow + onlineEventRowSize
	buf := make([]byte, stringsOff+paramStringsTail)

	writeParamHeader(buf, "ONLINE_EVENT_PARAM", onlineEventParamVersion, rowCount, firstRow, stringsOff)
	binary.BigEndian.PutUint32(buf[0x40:], 0)                  // row id
	binary.BigEndian.PutUint32(buf[0x44:], uint32(firstRow))   // data offset
	binary.BigEndian.PutUint32(buf[0x48:], uint32(stringsOff)) // name offset
	binary.BigEndian.PutUint16(buf[firstRow+eventChestThresholdOffset:], threshold)
	return buf
}

// writeParamHeader fills the 0x40-byte PARAM header of docs/regulation-format.md
// section 8: the strings offset (which is also the end of the row-data block),
// the zero/flag pair, the paramdef data version, the row count, the
// space-padded type name, the FF 03 01 FF magic, and the first row offset.
// The twelve zero bytes at +0x34 and everything past the rows come from the
// caller's zeroed buffer.
func writeParamHeader(buf []byte, paramType string, version, rowCount, firstRow, stringsOff int) {
	binary.BigEndian.PutUint32(buf[0x00:], uint32(stringsOff))
	binary.BigEndian.PutUint16(buf[0x04:], 0) // the documented zero
	binary.BigEndian.PutUint16(buf[0x06:], 0) // flag, zero in both stock files
	binary.BigEndian.PutUint16(buf[0x08:], uint16(version))
	binary.BigEndian.PutUint16(buf[0x0A:], uint16(rowCount))
	copy(buf[0x0C:], paramType) // NUL-terminated from the zeroed buffer
	// Space padding starts after the name's NUL terminator and runs to 0x2C.
	for i := 0x0C + len(paramType) + 1; i < 0x2C; i++ {
		buf[i] = ' '
	}
	buf[0x2C], buf[0x2D], buf[0x2E], buf[0x2F] = 0xFF, 0x03, 0x01, 0xFF
	binary.BigEndian.PutUint32(buf[0x30:], uint32(firstRow))
}
