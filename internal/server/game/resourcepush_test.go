package game

import (
	"testing"
	"time"

	"github.com/sstreight/dso/internal/config"
)

// The login push schedule is derived from whatever is switched on, not fixed.
// That matters because the client discards all but one entry per applier pass,
// so the run has to stay correctly spaced as features come and go — and the
// order has to hold, since the chest's prize must precede its arm.
func TestLoginResourcePushesFollowConfig(t *testing.T) {
	const (
		lotFile    = "../../../data/regpush/stock/ItemLotParam2_SvrEvent.param"
		onlineFile = "../../../data/regpush/stock/OnlineEventParam.param"
	)

	tests := []struct {
		name     string
		schedule *config.Schedule
		want     []string // "feature:path", in order
	}{
		{
			name: "nothing enabled sends nothing",
			want: nil,
		},
		{
			name:     "obelisk alone",
			schedule: activeNowSchedule("hello", 0),
			want:     []string{"obelisk:regulation.fmg"},
		},
		{
			name:     "chest alone, prize before arm",
			schedule: activeNowSchedule("", 5600000),
			want: []string{
				"event_chest:ItemLotParam2_SvrEvent.param",
				"event_chest:OnlineEventParam.param",
			},
		},
		{
			name:     "both, obelisk first",
			schedule: activeNowSchedule("hello", 5600000),
			want: []string{
				"obelisk:regulation.fmg",
				"event_chest:ItemLotParam2_SvrEvent.param",
				"event_chest:OnlineEventParam.param",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The chest's payloads are built from the operator's extracted game
			// data, which lives in /data/ and is not in the repo. Without it the
			// chest contributes no pushes, so a case that expects any would fail
			// for a reason unrelated to the ordering under test. Skip the same way
			// the other data-dependent tests in this package do.
			if tc.schedule != nil && len(tc.schedule.Chest.Periods) > 0 {
				mustReadOrSkip(t, lotFile)
				mustReadOrSkip(t, onlineFile)
			}

			svc, log, _ := testService(t)
			svc.cfg.Schedule = tc.schedule
			svc.cfg.ScheduleMode = config.ScheduleModeDates
			svc.cfg.EventChestLotParamFile = lotFile
			svc.cfg.EventChestOnlineEventFile = onlineFile

			got := svc.loginResourcePushes(log)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d pushes, want %d: %+v", len(got), len(tc.want), got)
			}
			for i, want := range tc.want {
				if key := got[i].feature + ":" + got[i].path; key != want {
					t.Errorf("push %d = %q, want %q", i, key, want)
				}
				if len(got[i].data) == 0 {
					t.Errorf("push %d (%s) carries no payload", i, want)
				}
			}
		})
	}
}

// activeNowSchedule builds a schedule whose entries are active right now:
// dates mode matches the wall clock literally, so a window straddling now is
// the simplest fixture. An empty text or item leaves that section empty, which
// is how a feature stays off.
func activeNowSchedule(text string, item uint64) *config.Schedule {
	now := time.Now()
	s := &config.Schedule{}
	if text != "" {
		s.Obelisk.States = []config.ObeliskState{{
			Start: now.Add(-time.Hour), End: now.Add(time.Hour), Text: text,
		}}
	}
	if item != 0 {
		s.Chest.Periods = []config.ChestPeriod{{
			Start: now.Add(-time.Hour), End: now.Add(time.Hour),
			Items: []config.ChestItem{{Item: item}},
		}}
	}
	return s
}

// A player who quits during the run must not leave a goroutine pushing into a
// session nobody is on the other end of — and a fast relog must not overlap two
// runs, which would collapse the spacing the client depends on.
func TestResourcePushRunStopsWhenSessionEnds(t *testing.T) {
	svc, log, cs := testService(t)
	// Long enough that the test would hang, not merely flake, if the abandon
	// path were broken. cs.conn is nil here, so a send would panic — which is
	// the assertion: nothing may be sent after the session ends.
	svc.cfg.RegulationPushDelaySeconds = 3600
	cs.done = make(chan struct{})
	close(cs.done)

	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.sendResourcePushes(log, cs, []resourcePush{
			{feature: "obelisk", path: "regulation.fmg", data: []byte{1}},
			{feature: "obelisk", path: "regulation.fmg", data: []byte{2}},
		})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("sendResourcePushes did not return after the session ended")
	}
}
