package game

import (
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"
	"os"
	"time"

	"github.com/sstreight/dso/internal/config"
)

// The Majula event chest.
//
// SOLVED AND REPRODUCED LIVE 2026-08-06 — see tasks/majula-event-chest.md for the
// full chain. The short version:
//
//   - Majula holds two chest objects at identical coordinates. 10045500 is the
//     ordinary one (Soul Vessel). 10045510 is the event one, and its component
//     reads a different item lot: ItemLotParam2_SvrEvent row 10045500.
//   - That component refuses to arm while a per-object claim counter is >= a
//     u16 threshold in OnlineEventParam row 0 at +2. That threshold is zero in
//     every regulation FromSoftware ever published, so 0 >= 0 held forever and
//     the chest could not open offline.
//   - On a successful claim the game writes the threshold INTO the counter. So
//     each new, higher threshold reopens the chest exactly once. That is the
//     whole weekly-rotation mechanism, and it is entirely client-side.
//
// Which makes a rotation two same-size edits pushed over 0x038B: raise the
// threshold to re-arm, and rewrite the lot row to change the prize.
const (
	// eventChestLotRow is the ItemLotParam2_SvrEvent row the event chest reads.
	// It is the only map-object lot id present in that table at all.
	eventChestLotRow = 10045500

	// eventChestItemOffset is the item id within an ITEM_LOT_PARAM2 row.
	//
	// CONFIRMED by claim: the row held 0x0399EFA0 = 60420000 here, and the chest
	// handed over a Torch.
	eventChestItemOffset = 0x2C

	// eventChestQuantityOffset is the slot-0 quantity byte within an
	// ITEM_LOT_PARAM2 row (docs/regulation-format.md section 8.1: ten slots,
	// quantity byte at +0x04). The shipped event lots sit at 1; the official
	// weekly prizes carried quantities (x2-x5, docs/features.md section 17), so
	// each scheduled item's quantity is written here (slot j at +0x04+j).
	//
	// The byte's meaning is inferred from the format analysis and the soul-lot
	// cross-check, not from a captured official push - the verification recipe
	// lives in tasks/majula-event-chest.md.
	eventChestQuantityOffset = 0x04

	// eventChestEnableOffset is the slot-0 enable flag within the row; slot j's
	// is at +0x22+j.
	eventChestEnableOffset = 0x22

	// eventChestWeightOffset is the slot-0 weight within the row; slot j's
	// f32 is at +0x54+4j.
	eventChestWeightOffset = 0x54

	// chestSlotCount is the number of item slots an ITEM_LOT_PARAM2 row carries
	// (docs/regulation-format.md section 8.1). The builder writes one slot per
	// schedule item; slots beyond the item count keep their stock sentinel.
	chestSlotCount = 10

	// chestSlotStride is the byte distance between slot j's fields and slot j+1's
	// for the item id and weight fields (u32 each); quantity and enable are
	// single bytes at +0x04+j and +0x22+j.
	chestSlotStride = 4

	// eventChestThresholdOffset is the claim threshold within OnlineEventParam
	// row 0 — the u16 at +2, read by the arm method at 0x58E360.
	eventChestThresholdOffset = 2

	onlineEventParamName = "OnlineEventParam.param"
	svrEventLotParamName = "ItemLotParam2_SvrEvent.param"
)

// eventChestPushes arms the chest with the prize for the active schedule
// period, or nothing when no schedule is configured or no period is active
// (the stock Soul Vessel world).
//
// Two pushes, never two entries in one. The applier accepts at most ONE entry
// per pass: 0x770438 rejects anything not strictly greater than the best
// accepted so far, and 0x770454 recomputes that comparison after each accept, so
// two entries carrying the same version means the second is dropped. We send the
// same version every time deliberately, so bundling would guarantee the loss.
//
// The caller spaces them apart in time for the same reason — see
// sendResourcePushes. Landing in one frame is as bad as sharing one push.
//
// The lot goes first so that if only one lands, the chest stays shut rather than
// opening on the wrong prize.
func (s *Service) eventChestPushes(log *slog.Logger) []resourcePush {
	cfg := s.cfg
	if cfg.Schedule == nil {
		return nil
	}

	ordinal, cycle, ok, err := activeScheduleIndex(chestWindows(cfg.Schedule),
		cfg.ScheduleMode, cfg.ScheduleReplayStart, time.Now())
	if err != nil {
		log.Warn("event chest: cannot resolve active period, chest stays shut", "err", err)
		return nil
	}
	if !ok {
		// No schedule configured, or no period active right now: the chest
		// rests at its stock Soul Vessel. A gap is a feature, not a failure.
		return nil
	}
	period := cfg.Schedule.Chest.Periods[ordinal]

	// The threshold only has to exceed the client's stored counter, and we cannot
	// read that. Making it climb with the period keeps it ahead of any counter a
	// previous period wrote, and the lockout-counter base covers thresholds
	// already spent before the schedule was switched on.
	threshold := chestThreshold(cfg.MajulaEventLockoutCounter, ordinal, cycle,
		len(cfg.Schedule.Chest.Periods))
	if threshold > 0xFFFF {
		log.Warn("event chest: threshold would overflow u16, rotation halted",
			"threshold", threshold)
		return nil
	}

	lot, err := os.ReadFile(cfg.EventChestLotParamFile)
	if err != nil {
		log.Warn("event chest: cannot read lot param", "file", cfg.EventChestLotParamFile, "err", err)
		return nil
	}
	if err := setChestSlots(lot, eventChestLotRow, period.Items); err != nil {
		log.Warn("event chest: cannot set items", "err", err)
		return nil
	}

	online, err := os.ReadFile(cfg.EventChestOnlineEventFile)
	if err != nil {
		log.Warn("event chest: cannot read online event param", "file", cfg.EventChestOnlineEventFile, "err", err)
		return nil
	}
	if err := setParamRowU16(online, 0, eventChestThresholdOffset, uint16(threshold)); err != nil {
		log.Warn("event chest: cannot set threshold", "err", err)
		return nil
	}

	log.Info("event chest: pushing active period",
		"period", ordinal,
		"cycle", cycle,
		"items", chestItemsLog(period.Items),
		"threshold", threshold)

	return []resourcePush{
		{path: svrEventLotParamName, data: lot},
		{path: onlineEventParamName, data: online},
	}
}

// paramRowOffset finds a row's data offset in a PARAM file.
//
// Layout is documented in docs/regulation-format.md section 8: row count is the
// u16 at +0x0A and the row index is rowCount entries of 12 bytes at +0x40, each
// (id, dataOffset, nameOffset), all big-endian.
func paramRowOffset(data []byte, rowID uint32) (int, error) {
	if len(data) < 0x40 {
		return 0, fmt.Errorf("param too short: %d bytes", len(data))
	}
	rowCount := int(binary.BigEndian.Uint16(data[0x0A:0x0C]))
	for i := range rowCount {
		e := 0x40 + i*12
		if e+12 > len(data) {
			return 0, fmt.Errorf("row index runs past end of file")
		}
		if binary.BigEndian.Uint32(data[e:e+4]) == rowID {
			return int(binary.BigEndian.Uint32(data[e+4 : e+8])), nil
		}
	}
	return 0, fmt.Errorf("row %d not found among %d rows", rowID, rowCount)
}

// setParamRowU32, setParamRowU16 and setParamRowU8 edit a field in place.
//
// In place is not an implementation detail here: the client compares the pushed
// payload's size against the loaded resource's and discards any mismatch without
// a word (0x770DE4). Editing bytes of the real file is the only way to be sure
// the size is right, which is why these take the loaded file rather than
// building one.
func setParamRowU32(data []byte, rowID uint32, offset int, value uint32) error {
	row, err := paramRowOffset(data, rowID)
	if err != nil {
		return err
	}
	if row+offset+4 > len(data) {
		return fmt.Errorf("field at row %d +%d runs past end of file", rowID, offset)
	}
	binary.BigEndian.PutUint32(data[row+offset:], value)
	return nil
}

func setParamRowU16(data []byte, rowID uint32, offset int, value uint16) error {
	row, err := paramRowOffset(data, rowID)
	if err != nil {
		return err
	}
	if row+offset+2 > len(data) {
		return fmt.Errorf("field at row %d +%d runs past end of file", rowID, offset)
	}
	binary.BigEndian.PutUint16(data[row+offset:], value)
	return nil
}

func setParamRowU8(data []byte, rowID uint32, offset int, value uint8) error {
	row, err := paramRowOffset(data, rowID)
	if err != nil {
		return err
	}
	if row+offset+1 > len(data) {
		return fmt.Errorf("field at row %d +%d runs past end of file", rowID, offset)
	}
	data[row+offset] = value
	return nil
}

// setChestSlots writes the period's items into the lot row's slots.
//
// Each item goes into its own slot: id at +0x2C+4j, quantity at +0x04+j,
// enable flag 1 at +0x22+j, weight 1.0 at +0x54+4j. Slots beyond the item
// count keep their stock sentinel (id 10, zero quantity/enable/weight), which
// is what the shipped row already has.
//
// The enable flag and weight are written unconditionally: the lot file is
// re-read from the stock copy on every push, so nothing persists between
// periods, but the stock row's slot values still have to be overwritten -
// slot 0 carries the stock Torch, and slots 1+ ship disabled with zero weight.
// The header bytes (+0x00) are NOT touched - the stock 03 01 class (flat
// grant) is what the chest's own row ships with, and 0114's two-slot upgrade
// lots share that class (docs/regulation-format.md section 8.1).
func setChestSlots(data []byte, rowID uint32, items []config.ChestItem) error {
	if len(items) == 0 || len(items) > chestSlotCount {
		return fmt.Errorf("period carries %d items, want 1..%d", len(items), chestSlotCount)
	}
	row, err := paramRowOffset(data, rowID)
	if err != nil {
		return err
	}
	// Bounds: the highest byte written is the weight of the last used slot.
	last := row + eventChestWeightOffset + (len(items)-1)*chestSlotStride + 4
	if last > len(data) {
		return fmt.Errorf("slot %d runs past end of file", len(items)-1)
	}
	for j, it := range items {
		setParamRowU32At(data, row, eventChestItemOffset+j*chestSlotStride, uint32(it.Item))
		data[row+eventChestQuantityOffset+j] = it.Quantity
		data[row+eventChestEnableOffset+j] = 1 // enable
		binary.BigEndian.PutUint32(data[row+eventChestWeightOffset+j*chestSlotStride:],
			math.Float32bits(1.0))
	}
	return nil
}

// setParamRowU32At writes a u32 at an absolute offset, for the slot loop above
// which has already resolved the row.
func setParamRowU32At(data []byte, row, offset int, value uint32) {
	binary.BigEndian.PutUint32(data[row+offset:], value)
}

// chestItemsLog formats a period's items for the log lines: one "id xN"
// string per item. Quantities are included because they are an unverified
// write that the live-verification session will want to see per push.
func chestItemsLog(items []config.ChestItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = fmt.Sprintf("%d x%d", it.Item, it.Quantity)
	}
	return out
}
