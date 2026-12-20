package game

import (
	"context"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/server/authtoken"
	"github.com/sstreight/dso/internal/server/store"
)

// The boundary re-push (C5): a client connected across a schedule boundary
// sees the new world without relogging, and the re-push can never overlap an
// in-flight push run for the same session (review B2).
//
// The boundary tests cross schedule boundaries with an injected clock rather
// than short-lived real-time entries: the key is a pure function of (config,
// now), and the service computes "now" through Service.now, so a test moves
// the clock and the outcome is exact — no sleeps racing wall time, and -race
// sees the same interleavings every run.

const repushLogMsg = "event schedule re-push"

// fakeClock is the injectable clock the boundary tests stand in for time.Now.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// captureLog records the messages the service logs, so a test can count the
// per-session re-push lines the way an operator would read them.
type captureLog struct {
	mu       sync.Mutex
	messages []string
}

func (h *captureLog) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureLog) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.messages = append(h.messages, r.Message)
	return nil
}

func (h *captureLog) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureLog) WithGroup(string) slog.Handler      { return h }

func (h *captureLog) count(msg string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.messages {
		if m == msg {
			n++
		}
	}
	return n
}

// repushService builds a service with a capture logger, an injected clock, and
// one registered session. The push delay is set to an hour so that any run
// that does have pushes waits before its first one: cs.conn is nil here, so a
// send would panic — which is itself an assertion that nothing reaches the
// wire in these tests.
func repushService(t *testing.T) (*Service, *clientSession, *captureLog, *fakeClock) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	h := &captureLog{}
	log := slog.New(h)
	svc := New(config.Default(), log, authtoken.NewRegistry(), st)
	svc.cfg.RegulationPushDelaySeconds = 3600

	clk := &fakeClock{t: time.Now()}
	svc.now = clk.now

	cs := &clientSession{log: log, done: make(chan struct{})}
	t.Cleanup(cs.close)
	svc.sessions["peer"] = cs
	return svc, cs, h, clk
}

func guardInFlight(cs *clientSession) bool {
	cs.pushMu.Lock()
	defer cs.pushMu.Unlock()
	return cs.runInFlight
}

// awaitGuardClears waits, bounded, for a run's guard to clear after the
// session ended: the run goroutine notices cs.done and releases it. The bound
// turns a broken release into a failure instead of a hang.
func awaitGuardClears(t *testing.T, cs *clientSession) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !guardInFlight(cs) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("resource-push run guard never cleared after the session ended")
}

// login drives the real login handler, which is how the login push path is
// proven to go through the same guarded helper as the re-push.
func login(t *testing.T, svc *Service, cs *clientSession) {
	t.Helper()
	payload, err := hex.DecodeString(capturedWaitForUserLogin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleWaitForUserLogin(cs.log, cs, payload); err != nil {
		t.Fatalf("login failed: %v", err)
	}
}

// The key changes when a boundary is crossed, in both schedule modes, and the
// states it moves between are all distinct: none, gap, and each active entry.
func TestScheduleKeyChangesOnBoundary(t *testing.T) {
	base := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	hour := time.Hour
	cfg := config.Config{
		ScheduleMode:              config.ScheduleModeDates,
		MajulaEventLockoutCounter: 1000,
		Schedule: &config.Schedule{
			Chest: config.ChestSection{Periods: []config.ChestPeriod{
				{Start: base, End: base.Add(24 * hour), Items: []config.ChestItem{{Item: 1}}},
				{Start: base.Add(24 * hour), End: base.Add(48 * hour), Items: []config.ChestItem{{Item: 2}}},
			}},
			Obelisk: config.ObeliskSection{States: []config.ObeliskState{
				{Start: base, End: base.Add(24 * hour), Text: "one"},
				{Start: base.Add(24 * hour), End: base.Add(48 * hour), Text: "two"},
			}},
		},
	}
	key := func(t *testing.T, at time.Time) string {
		t.Helper()
		k, err := scheduleKeyFor(cfg, at)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	before := key(t, base.Add(-hour))  // gap: before the first period
	in0 := key(t, base.Add(hour))      // period 0
	in1 := key(t, base.Add(25*hour))   // period 1
	after := key(t, base.Add(49*hour)) // gap: after the last period

	if before == in0 {
		t.Error("entering a period did not change the key")
	}
	if in0 == in1 {
		t.Error("crossing a boundary did not change the key")
	}
	if in1 == after {
		t.Error("leaving a period did not change the key")
	}
	// The chest part carries the COMPUTED threshold, not just the ordinal:
	// counter+ordinal in dates mode.
	if !strings.Contains(in0, "1000") || !strings.Contains(in1, "1001") {
		t.Errorf("key does not carry the computed threshold: in0=%q in1=%q", in0, in1)
	}
}

// A rotation cycle rollover re-enters the same ordinal in a new cycle. The
// threshold ladder keeps climbing (counter+cycle*n+ordinal), so the key must
// register the change even though the entry itself is unchanged.
func TestScheduleKeyRotationRollover(t *testing.T) {
	base := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	cfg := config.Config{
		ScheduleMode:              config.ScheduleModeRotation,
		ScheduleReplayStart:       base.Format(time.RFC3339),
		MajulaEventLockoutCounter: 1000,
		Schedule: &config.Schedule{
			Chest: config.ChestSection{Periods: []config.ChestPeriod{
				{Start: base, End: base.Add(6 * time.Hour), Items: []config.ChestItem{{Item: 1}}},
				{Start: base.Add(18 * time.Hour), End: base.Add(24 * time.Hour), Items: []config.ChestItem{{Item: 2}}},
			}},
		},
	}
	key := func(t *testing.T, at time.Time) string {
		t.Helper()
		k, err := scheduleKeyFor(cfg, at)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	// Cycle 0, period 0: threshold 1000 + 0*2 + 0.
	c0 := key(t, base.Add(time.Hour))
	// Gap inside cycle 0 (pos 10h falls between the periods).
	gap := key(t, base.Add(10*time.Hour))
	// Cycle 1, period 0 again: threshold 1000 + 1*2 + 0 — same entry, new
	// cycle, new threshold.
	c1 := key(t, base.Add(25*time.Hour))

	if c0 == gap || gap == c1 || c0 == c1 {
		t.Errorf("rollover states not distinct: c0=%q gap=%q c1=%q", c0, gap, c1)
	}
	if !strings.Contains(c0, "1000") || !strings.Contains(c1, "1002") {
		t.Errorf("rollover key does not carry the new cycle's threshold: c0=%q c1=%q", c0, c1)
	}
}

// "No schedule" and "schedule but nothing active" are distinct from each other
// and from any active state, so entering or leaving the schedule itself
// registers as a change. An unparseable rotation anchor is an error, matching
// activeScheduleIndex — Config.Validate rules it out at load.
func TestScheduleKeyEmptyStates(t *testing.T) {
	none, err := scheduleKeyFor(config.Config{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	gap, err := scheduleKeyFor(config.Config{Schedule: &config.Schedule{}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if none == gap {
		t.Errorf("no-schedule and gap keys are identical: %q", none)
	}

	base := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	active := config.Config{
		ScheduleMode: config.ScheduleModeDates,
		Schedule: &config.Schedule{
			Obelisk: config.ObeliskSection{States: []config.ObeliskState{
				{Start: base, End: base.Add(24 * time.Hour), Text: "one"},
			}},
		},
	}
	on, err := scheduleKeyFor(active, base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if none == on || gap == on {
		t.Errorf("active key collides with an empty state: on=%q none=%q gap=%q", on, none, gap)
	}

	bad := config.Config{
		ScheduleMode:        config.ScheduleModeRotation,
		ScheduleReplayStart: "not-a-time",
		Schedule: &config.Schedule{
			Chest: config.ChestSection{Periods: []config.ChestPeriod{
				{Start: base, End: base.Add(time.Hour), Items: []config.ChestItem{{Item: 1}}},
			}},
		},
	}
	if _, err := scheduleKeyFor(bad, time.Now()); err == nil {
		t.Error("scheduleKeyFor accepted an unparseable rotation anchor")
	}
}

// The re-push fires exactly once per boundary: one re-push line and one
// recorded-key update when the key changes, and nothing on the ticks that
// follow while the key holds.
func TestRepushFiresOncePerBoundary(t *testing.T) {
	svc, cs, h, clk := repushService(t)
	start := time.Now()
	// Both windows sit in the future relative to the fake clock's start, so
	// the real clock (which the push sources read directly) is in a gap and
	// runs have nothing to send.
	svc.cfg.Schedule = &config.Schedule{
		Obelisk: config.ObeliskSection{States: []config.ObeliskState{
			{Start: start.Add(time.Hour), End: start.Add(2 * time.Hour), Text: "one"},
			{Start: start.Add(2 * time.Hour), End: start.Add(3 * time.Hour), Text: "two"},
		}},
	}
	clk.set(start)

	keyGap, err := scheduleKeyFor(svc.cfg, start)
	if err != nil {
		t.Fatal(err)
	}
	keyOn, err := scheduleKeyFor(svc.cfg, start.Add(90*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if keyGap == keyOn {
		t.Fatal("fixture: the boundary does not change the key")
	}

	// A session as if it had logged in during the gap: identified, with the
	// gap key recorded. No run exists, so the guard is free.
	cs.setIdentity("comradesean", 1)
	cs.lastPushedKey = keyGap

	// A tick before the boundary: nothing to do.
	svc.maybeRepushOnScheduleChange()
	if n := h.count(repushLogMsg); n != 0 {
		t.Fatalf("re-push fired with no boundary crossed (%d lines)", n)
	}

	// Cross into the first state.
	clk.set(start.Add(90 * time.Minute))
	svc.maybeRepushOnScheduleChange()
	if n := h.count(repushLogMsg); n != 1 {
		t.Errorf("re-push fired %d times at the boundary, want 1", n)
	}
	if cs.lastPushedKey != keyOn {
		t.Errorf("recorded key = %q, want the boundary key %q", cs.lastPushedKey, keyOn)
	}

	// Ticks with the key unchanged must not re-push again.
	for i := 0; i < 3; i++ {
		svc.maybeRepushOnScheduleChange()
	}
	if n := h.count(repushLogMsg); n != 1 {
		t.Errorf("re-push fired %d times total, want 1", n)
	}
}

// With no schedule configured — or one configured with nothing active — the
// key is constant, so no re-push ever fires. A session that has never been
// pushed is left alone too: its login push will carry the current state.
func TestNoRepushWhenScheduleEmpty(t *testing.T) {
	t.Run("no schedule", func(t *testing.T) {
		svc, cs, h, clk := repushService(t)
		clk.set(time.Now())
		// cfg.Schedule stays nil: the key is the constant none-state.

		login(t, svc, cs)
		key, err := scheduleKeyFor(svc.cfg, clk.now())
		if err != nil {
			t.Fatal(err)
		}
		if cs.lastPushedKey != key {
			t.Errorf("login run recorded %q, want %q", cs.lastPushedKey, key)
		}
		for i := 0; i < 3; i++ {
			svc.maybeRepushOnScheduleChange()
		}
		if n := h.count(repushLogMsg); n != 0 {
			t.Errorf("re-push fired %d times with no schedule, want 0", n)
		}
	})

	t.Run("schedule configured, nothing active", func(t *testing.T) {
		svc, cs, h, clk := repushService(t)
		start := time.Now()
		clk.set(start)
		// Entirely in the past: a constant gap key.
		svc.cfg.Schedule = &config.Schedule{
			Obelisk: config.ObeliskSection{States: []config.ObeliskState{
				{Start: start.Add(-48 * time.Hour), End: start.Add(-24 * time.Hour), Text: "old"},
			}},
		}

		login(t, svc, cs)
		for i := 0; i < 3; i++ {
			svc.maybeRepushOnScheduleChange()
		}
		if n := h.count(repushLogMsg); n != 0 {
			t.Errorf("re-push fired %d times in a gap, want 0", n)
		}
	})

	t.Run("session that never pushed is left alone", func(t *testing.T) {
		svc, cs, h, clk := repushService(t)
		start := time.Now()
		clk.set(start)
		// An active state, so the current key is not the empty one — but the
		// session has no identity and no recorded key: its login is still to
		// come, and a push now would risk being discarded before the applier
		// is up.
		svc.cfg.Schedule = &config.Schedule{
			Obelisk: config.ObeliskSection{States: []config.ObeliskState{
				{Start: start.Add(-time.Hour), End: start.Add(time.Hour), Text: "one"},
			}},
		}
		for i := 0; i < 3; i++ {
			svc.maybeRepushOnScheduleChange()
		}
		if n := h.count(repushLogMsg); n != 0 {
			t.Errorf("re-push fired %d times at a never-pushed session, want 0", n)
		}
		if cs.lastPushedKey != "" {
			t.Errorf("never-pushed session recorded key %q", cs.lastPushedKey)
		}
	})
}

// B2(a): a boundary crossing WHILE a login run is in flight starts no
// concurrent run for that session. The re-push is skipped, the recorded key
// stays stale, and a later tick — once the run completes — fires it.
func TestRepushDoesNotOverlapInFlightRun(t *testing.T) {
	svc, cs, h, clk := repushService(t)
	start := time.Now()
	// State 0 straddles the real clock with room to spare, so the login run
	// has a push to space and its guard stays open for the (simulated hour)
	// delay; state 1 is the boundary the fake clock crosses.
	svc.cfg.Schedule = &config.Schedule{
		Obelisk: config.ObeliskSection{States: []config.ObeliskState{
			{Start: start.Add(-time.Hour), End: start.Add(time.Hour), Text: "one"},
			{Start: start.Add(time.Hour), End: start.Add(2 * time.Hour), Text: "two"},
		}},
	}
	clk.set(start)

	keyA, err := scheduleKeyFor(svc.cfg, start)
	if err != nil {
		t.Fatal(err)
	}
	keyB, err := scheduleKeyFor(svc.cfg, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	// The real login handler: the run starts, records its key synchronously,
	// and holds the guard for the run's span.
	login(t, svc, cs)
	if cs.lastPushedKey != keyA {
		t.Fatalf("login run recorded %q, want %q", cs.lastPushedKey, keyA)
	}
	if !guardInFlight(cs) {
		t.Fatal("login run did not hold the guard")
	}

	// Cross the boundary while the run is in flight: the sweep must skip.
	clk.set(start.Add(time.Hour))
	svc.maybeRepushOnScheduleChange()
	if n := h.count(repushLogMsg); n != 0 {
		t.Errorf("re-push fired %d times during an in-flight run, want 0", n)
	}
	if cs.lastPushedKey != keyA {
		t.Errorf("skipped re-push updated the recorded key to %q, want it stale at %q",
			cs.lastPushedKey, keyA)
	}
	if !guardInFlight(cs) {
		t.Error("the in-flight run's guard closed by itself")
	}

	// The run completes: the session ends, the run abandons, the guard clears.
	cs.close()
	awaitGuardClears(t, cs)

	// A later tick re-pushes the boundary state — exactly once.
	svc.maybeRepushOnScheduleChange()
	if n := h.count(repushLogMsg); n != 1 {
		t.Errorf("re-push fired %d times after the run completed, want 1", n)
	}
	if cs.lastPushedKey != keyB {
		t.Errorf("recorded key = %q, want %q", cs.lastPushedKey, keyB)
	}
}

// B2(b): a re-push skipped because a run was in flight is never lost. Two
// boundaries cross while the run is in flight; when it completes, one later
// tick converges the session onto the LATEST state — the skipped re-pushes
// are not replayed one by one, and the session is not left stale until its
// next login.
func TestRepushSkippedDuringRunConverges(t *testing.T) {
	svc, cs, h, clk := repushService(t)
	start := time.Now()
	svc.cfg.Schedule = &config.Schedule{
		Obelisk: config.ObeliskSection{States: []config.ObeliskState{
			{Start: start.Add(-time.Hour), End: start.Add(time.Hour), Text: "one"},
			{Start: start.Add(time.Hour), End: start.Add(2 * time.Hour), Text: "two"},
			{Start: start.Add(2 * time.Hour), End: start.Add(3 * time.Hour), Text: "three"},
		}},
	}
	clk.set(start)

	keyA, err := scheduleKeyFor(svc.cfg, start)
	if err != nil {
		t.Fatal(err)
	}
	keyC, err := scheduleKeyFor(svc.cfg, start.Add(150*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if keyA == keyC {
		t.Fatal("fixture: the boundaries do not change the key")
	}

	login(t, svc, cs)
	if !guardInFlight(cs) {
		t.Fatal("login run did not hold the guard")
	}

	// Two boundaries cross while the run is in flight; both re-pushes are
	// skipped and neither updates the recorded key.
	clk.set(start.Add(61 * time.Minute))
	svc.maybeRepushOnScheduleChange()
	clk.set(start.Add(150 * time.Minute))
	svc.maybeRepushOnScheduleChange()
	if n := h.count(repushLogMsg); n != 0 {
		t.Errorf("re-push fired %d times during an in-flight run, want 0", n)
	}
	if cs.lastPushedKey != keyA {
		t.Errorf("recorded key = %q, want it stale at %q", cs.lastPushedKey, keyA)
	}

	// The run completes; one tick converges the session onto the latest key.
	cs.close()
	awaitGuardClears(t, cs)
	svc.maybeRepushOnScheduleChange()
	if n := h.count(repushLogMsg); n != 1 {
		t.Errorf("re-push fired %d times after the run completed, want 1", n)
	}
	if cs.lastPushedKey != keyC {
		t.Errorf("converged onto %q, want the latest key %q (intermediate states are not replayed)",
			cs.lastPushedKey, keyC)
	}
}
