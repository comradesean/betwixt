package game

import (
	"fmt"
	"strings"
	"time"

	"github.com/sstreight/dso/internal/config"
)

// Which schedule entry is active, and in which rotation cycle.
//
// Both consumers of the event schedule — the Majula chest (eventchest.go) and
// the obelisk (obelisk.go) — ask the same question of the parsed file, in
// both schedule modes, so the math lives here once instead of duplicated per
// feature:
//
//   - dates mode (the default): entries match the wall clock literally; an
//     entry is active while start <= now < end.
//   - rotation mode: the file's timeline loops from the anchor in
//     DSO_EVENT_SCHEDULE_REPLAY_START, gaps preserved. Per section,
//     cycleLength = lastEnd - firstStart; cycle = floor((now - anchor) /
//     cycleLength); pos = (now - anchor) mod cycleLength; entries match the
//     relative window [start-firstStart, end-firstStart). The same anchor
//     governs both sections; chest and obelisk each rotate through their own
//     section, and their cycle lengths differ, so they diverge naturally.
//
// A gap — no entry active — means no push and the stock world: Soul Vessel
// chest, worn-letters obelisk.

// scheduleWindow is the time half of a schedule section's entry; both
// config.ChestPeriod and config.ObeliskState reduce to it, so one lookup
// serves both sections.
type scheduleWindow struct {
	start, end time.Time
}

func chestWindows(s *config.Schedule) []scheduleWindow {
	ws := make([]scheduleWindow, len(s.Chest.Periods))
	for i, p := range s.Chest.Periods {
		ws[i] = scheduleWindow{start: p.Start, end: p.End}
	}
	return ws
}

func obeliskWindows(s *config.Schedule) []scheduleWindow {
	ws := make([]scheduleWindow, len(s.Obelisk.States))
	for i, st := range s.Obelisk.States {
		ws[i] = scheduleWindow{start: st.Start, end: st.End}
	}
	return ws
}

// parseReplayAnchor parses the rotation anchor, trimming surrounding
// whitespace first. Config.Validate trims before parsing — an env-file value
// can carry padding inside quotes, since envfile strips the quotes and not
// the padding — so a padded anchor boots clean; every runtime parse must trim
// the same way, or the clean boot would fail at every push.
func parseReplayAnchor(replayStart string) (time.Time, error) {
	return time.Parse(time.RFC3339, strings.TrimSpace(replayStart))
}

// activeScheduleIndex returns the ordinal of the section entry active at now,
// and the rotation cycle containing it (always 0 in dates mode). ok is false
// when the section is empty or no entry is active. replayStart is the RFC3339
// anchor rotation mode replays from; it is ignored in dates mode. An anchor
// that cannot be parsed is an error rather than a fallback: Config.Validate
// rules that out at load, so it can only mean a hand-assembled Config, and
// callers must log it, not paper over it.
func activeScheduleIndex(windows []scheduleWindow, mode config.ScheduleMode, replayStart string, now time.Time) (int, int64, bool, error) {
	if len(windows) == 0 {
		return 0, 0, false, nil
	}
	switch mode {
	case config.ScheduleModeDates:
		for i, w := range windows {
			if !now.Before(w.start) && now.Before(w.end) {
				return i, 0, true, nil
			}
		}
		return 0, 0, false, nil

	case config.ScheduleModeRotation:
		anchor, err := parseReplayAnchor(replayStart)
		if err != nil {
			return 0, 0, false, fmt.Errorf("rotation anchor %q: %w", replayStart, err)
		}
		first := windows[0].start
		last := windows[len(windows)-1].end
		cycleLength := last.Sub(first)
		if cycleLength <= 0 {
			// Validation (end > start, sorted, non-overlapping) rules this
			// out; never divide by it anyway.
			return 0, 0, false, nil
		}
		elapsed := now.Sub(anchor)
		if elapsed < 0 {
			// The anchor is validated to be at or before now at load; a now
			// before it means the clock moved backwards. No replay yet.
			return 0, 0, false, nil
		}
		cycle := int64(elapsed / cycleLength)
		pos := elapsed - time.Duration(cycle)*cycleLength
		for i, w := range windows {
			if pos >= w.start.Sub(first) && pos < w.end.Sub(first) {
				return i, cycle, true, nil
			}
		}
		return 0, 0, false, nil

	default:
		return 0, 0, false, fmt.Errorf("unknown schedule mode %q", mode)
	}
}

// scheduleKeyFor identifies the event world's push state at now: which chest
// period and which obelisk state are active, in which rotation cycle. It is
// the change-detection currency of the boundary re-push (see maybeRepushOn-
// ScheduleChange in game.go): the service holds one key, every session records
// the key its last push run started under, and a session is stale exactly when
// its recorded key differs from the current one.
//
// The key is deliberately mode-aware in what it carries:
//
//   - The chest part carries the COMPUTED threshold (dates: counter+ordinal;
//     rotation: counter+cycle*n+ordinal), not just the ordinal. A cycle
//     rollover re-enters the same ordinal in a new cycle with a new threshold,
//     and the threshold is what actually changes on the wire — so carrying it
//     makes the rollover register as a change on its own.
//   - The obelisk part carries the active state's ordinal (its text is the
//     whole payload; there is no threshold ladder).
//   - "gap" (schedule configured, no entry active) and "none" (no schedule at
//     all) are distinct from any active key and from each other, so entering
//     or leaving a period registers as a change in both directions.
//
// An unparseable rotation anchor is an error, matching activeScheduleIndex:
// Config.Validate rules it out at load, so it can only mean a hand-assembled
// Config, and callers must log it, not paper over it.
func scheduleKeyFor(cfg config.Config, now time.Time) (string, error) {
	s := cfg.Schedule
	if s == nil {
		return "chest=none obelisk=none", nil
	}

	chestOrdinal, chestCycle, chestOK, err := activeScheduleIndex(chestWindows(s),
		cfg.ScheduleMode, cfg.ScheduleReplayStart, now)
	if err != nil {
		return "", err
	}
	obsOrdinal, _, obsOK, err := activeScheduleIndex(obeliskWindows(s),
		cfg.ScheduleMode, cfg.ScheduleReplayStart, now)
	if err != nil {
		return "", err
	}

	chest, obs := "gap", "gap"
	if chestOK {
		threshold := chestThreshold(cfg.MajulaEventLockoutCounter, chestOrdinal,
			chestCycle, len(s.Chest.Periods))
		chest = fmt.Sprintf("on%d@%d", chestOrdinal, threshold)
	}
	if obsOK {
		obs = fmt.Sprintf("on%d", obsOrdinal)
	}
	return "chest=" + chest + " obelisk=" + obs, nil
}

// chestThreshold is the claim threshold for the period at (ordinal, cycle):
// lockout counter + cycle*numPeriods + ordinal. In dates mode cycle is 0, so
// the formula reduces to counter + ordinal. It is monotonic across both
// ordinals within a cycle and across cycles — cycle c ends at
// counter+(c+1)*n-1 and cycle c+1 opens at counter+(c+1)*n — so the ladder
// stays ahead of any threshold a previous period wrote into the client's
// counter, and every replay cycle re-arms each character exactly once.
func chestThreshold(counter uint64, ordinal int, cycle int64, numPeriods int) uint64 {
	return counter + uint64(cycle)*uint64(numPeriods) + uint64(ordinal)
}
