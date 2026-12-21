package game

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/sstreight/dso/internal/config"
)

// The Majula event chest.
//
// Reproduced live 2026-08-06; see tasks/majula-event-chest.md for the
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
// Which makes a rotation two payloads pushed over 0x038B: an OnlineEventParam
// carrying the new threshold, and the lot table with the chest row rewritten.
// Both are reconstructed byte-exact in code — eventchestparam.go — at the size
// the client loaded, because a size mismatch is discarded in silence.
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
	// schedule item; slots beyond the item count carry the stock sentinel.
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
// two entries carrying the same version means the second is dropped. The server sends the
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

	// The threshold only has to exceed the client's stored counter, and the server cannot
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

	lot, err := buildSvrEventLotParam(svrEventLotTableFor(cfg.RegulationPushVersionRequired), period.Items)
	if err != nil {
		log.Warn("event chest: cannot build lot param", "err", err)
		return nil
	}
	online := buildOnlineEventParam(uint16(threshold))

	log.Info("event chest: pushing active period",
		"period", ordinal,
		"cycle", cycle,
		"items", chestItemsLog(period.Items),
		"threshold", threshold,
		"lot_bytes", len(lot))

	return []resourcePush{
		{path: svrEventLotParamName, data: lot},
		{path: onlineEventParamName, data: online},
	}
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
