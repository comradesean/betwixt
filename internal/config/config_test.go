package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLogDispatchDefault pins the off-by-default posture: info level shows
// lifecycle only until DSO_LOGGING_DISPATCH=1 turns the per-message lines on.
func TestLogDispatchDefault(t *testing.T) {
	if Default().LogDispatch {
		t.Error("Default().LogDispatch = true, want false")
	}
}

// TestLogDispatchEnvRead checks the flag flows from the environment through
// Load like the rest of the DSO_LOGGING surface. The package directory has no
// dso.env, so Load's file step is a no-op and t.Setenv is the only source.
func TestLogDispatchEnvRead(t *testing.T) {
	t.Setenv("DSO_LOGGING_DISPATCH", "1")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.LogDispatch {
		t.Error("Load() with DSO_LOGGING_DISPATCH=1: LogDispatch = false, want true")
	}
}

// TestDebugRawEnvRead is the same flow for DSO_DEBUG_RAW: "1" and "true"
// enable capture, an unparseable value falls back to the default instead of
// failing the whole load.
func TestDebugRawEnvRead(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"1", true},
		{"true", true},
		{"maybe", false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("DSO_DEBUG_RAW", tc.value)
			c, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if c.DebugRaw != tc.want {
				t.Errorf("Load() with DSO_DEBUG_RAW=%q: DebugRaw = %v, want %v",
					tc.value, c.DebugRaw, tc.want)
			}
		})
	}
}

// TestValidateChestParamFiles pins the startup check: a schedule naming chest
// periods needs the two stock param files the chest payloads are built from
// to be set and stat-able. Without them the feature is silently dead at
// every login (eventchest.go warns per login and pushes nothing), so a
// missing file is operator intent broken, not a soft condition. The check is
// existence-only -- content parsing stays a per-login warn -- so any file
// passes: the cases below use empty files.
func TestValidateChestParamFiles(t *testing.T) {
	dir := t.TempDir()
	lot := filepath.Join(dir, "lot.param")
	online := filepath.Join(dir, "online.param")
	for _, p := range []string{lot, online} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	absent := filepath.Join(dir, "absent.param")

	chestSched, err := ParseSchedule([]byte(scheduleBody(periodA, "")))
	if err != nil {
		t.Fatal(err)
	}
	obsSched, err := ParseSchedule([]byte(scheduleBody("", stateA)))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		sched   *Schedule
		lot     string
		online  string
		wantErr string // expected error substring; "" means no error
	}{
		{"lot param file missing", chestSched, "", online, lotParamKey},
		{"online event file missing", chestSched, lot, "", onlineEventKey},
		{"lot param file not statable", chestSched, absent, online, absent},
		{"online event file not statable", chestSched, lot, absent, absent},
		{"both param files set", chestSched, lot, online, ""},
		{"no schedule skips the check", nil, "", "", ""},
		{"obelisk-only schedule skips the check", obsSched, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			cfg.Schedule = tc.sched
			cfg.EventChestLotParamFile = tc.lot
			cfg.EventChestOnlineEventFile = tc.online
			err := cfg.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate error = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// TestLoadRequiresChestParamFiles pins the wiring that makes the check a
// startup failure rather than a per-login one: Config.Validate runs inside
// Load, and Load is the startup path (cmd/dsoserver calls it before any
// service exists), so a chest schedule with missing param files is refused
// at boot.
func TestLoadRequiresChestParamFiles(t *testing.T) {
	dir := t.TempDir()
	sched := filepath.Join(dir, "schedule.json")
	if err := os.WriteFile(sched, []byte(scheduleBody(periodA, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	isolateScheduleEnv(t)
	t.Setenv(scheduleFileKey, sched)

	t.Run("missing param files refused", func(t *testing.T) {
		// isolateScheduleEnv already unset both knobs, and the defaults are
		// empty, so Load sees an unset schedule-mandated pair.
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), lotParamKey) {
			t.Fatalf("Load accepted a chest schedule with no param files; error = %v", err)
		}
	})
	t.Run("existing param files accepted", func(t *testing.T) {
		setChestParamFiles(t, dir)
		if _, err := Load(); err != nil {
			t.Fatalf("Load refused existing param files: %v", err)
		}
	})
}
