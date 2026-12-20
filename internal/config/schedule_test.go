package config

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

const (
	envFileKey      = "DSO_ENV_FILE"
	scheduleFileKey = "DSO_SCHEDULE_FILE"
	scheduleModeKey = "DSO_EVENT_SCHEDULE_MODE"
	replayStartKey  = "DSO_EVENT_SCHEDULE_REPLAY_START"
	counterKey      = "DSO_MAJULA_EVENT_LOCKOUT_COUNTER"
	lotParamKey     = "DSO_EVENT_CHEST_LOT_PARAM_FILE"
	onlineEventKey  = "DSO_EVENT_CHEST_ONLINE_EVENT_FILE"
)

// Schedule fixtures: the majula-events-schedule shape, half-open [start, end)
// windows with explicit offsets.
const (
	periodA = `{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000}]}`
	periodB = `{"start":"2014-06-11T14:00:00+09:00","end":"2014-06-18T14:00:00+09:00","items":[{"item":61000000}]}`
	stateA  = `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"Seek the land of an ancient king,\nin the Black Gulch, deep below"}`
	stateB  = `{"start":"2014-08-26T00:00:00+09:00","end":"2014-09-30T00:00:00+09:00","text":"Seek the land of an ancient king,\npast the Iron Keep, upon a sea of flame"}`
)

func scheduleBody(periods, states string) string {
	return `{"chest":{"periods":[` + periods + `]},"obelisk":{"states":[` + states + `]}}`
}

// isolateEnv removes key from the process environment for the duration of the
// test and restores whatever was there afterwards. The bootstrap writes the
// anchor with os.Setenv, and TestExampleFileParses loads dso.env.example into
// the process environment without cleanup, so test order must not matter.
func isolateEnv(t *testing.T, key string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			os.Setenv(key, prev)
		} else {
			os.Unsetenv(key)
		}
	})
}

// isolateScheduleEnv isolates every schedule-related key, including the chest
// param-file knobs TestExampleFileParses leaves in the process environment.
func isolateScheduleEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		envFileKey, scheduleFileKey, scheduleModeKey, replayStartKey, counterKey,
		lotParamKey, onlineEventKey,
	} {
		isolateEnv(t, key)
	}
}

// setChestParamFiles points the two chest param-file knobs at existing empty
// files under dir. Validate requires them to exist whenever the schedule
// names chest periods; the check is existence-only, so the contents are
// irrelevant here.
func setChestParamFiles(t *testing.T, dir string) {
	t.Helper()
	for _, key := range []string{lotParamKey, onlineEventKey} {
		p := filepath.Join(dir, key)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, p)
	}
}

// captureStderr runs fn with os.Stderr redirected to a pipe and returns what
// was written. Load warns on stderr because it runs before the slog logger
// exists; this is how the warning is observed.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() { os.Stderr = orig }()
	out := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		out <- string(b)
	}()
	fn()
	w.Close()
	return <-out
}

func TestParseScheduleTable(t *testing.T) {
	text489 := `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"` +
		strings.Repeat("a", 489) + `"}`
	text490 := `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"` +
		strings.Repeat("a", 490) + `"}`
	// 489 two-byte runes: a byte-counting implementation would refuse this,
	// the UTF-16-unit rule must accept it.
	text489Wide := `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"` +
		strings.Repeat("é", 489) + `"}`
	// 489 runes but 490 UTF-16 units: 488 ASCII plus one astral-plane emoji.
	// The builder's cap counts units, so a rune count that fits is not enough.
	text488ASCIIPlusEmoji := `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"` +
		strings.Repeat("a", 488) + "\U0001F600" + `"}`
	// 488 runes, 489 UTF-16 units: the cap met exactly with the astral rune
	// counted as the two units it costs.
	text487ASCIIPlusEmoji := `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"` +
		strings.Repeat("a", 487) + "\U0001F600" + `"}`
	textEmpty := `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":""}`

	tests := []struct {
		name    string
		body    string
		wantErr string // substring the error must contain; "" means it must parse
	}{
		{"minimal", scheduleBody(periodA, ""), ""},
		{"empty object", `{}`, ""},
		{"gaps allowed", scheduleBody(periodA+`,{"start":"2014-08-26T14:00:00+09:00","end":"2014-09-08T00:00:00+09:00","items":[{"item":5620000}]}`, ""), ""},
		{"adjacent windows", scheduleBody(periodA+","+periodB, ""), ""},
		{"zulu offsets", scheduleBody(`{"start":"2014-06-05T05:00:00Z","end":"2014-06-11T05:00:00Z","items":[{"item":60511000}]}`, ""), ""},
		{"multi-item period",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"quantity":3},{"item":61000000}]}`, ""),
			""},
		{"underscore keys at every level",
			`{"_comment":"top","_provenance":"x","chest":{"_comment":"chest","periods":[` +
				`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000}],"_note":"n"}` +
				`]},"obelisk":{"_note":"obs","states":[` +
				`{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"hi","_note":"n"}` +
				`]}}`, ""},
		{"489-rune text", scheduleBody("", text489), ""},
		{"489 two-byte-rune text", scheduleBody("", text489Wide), ""},
		{"488 ASCII + emoji text (490 units)", scheduleBody("", text488ASCIIPlusEmoji), "UTF-16 units"},
		{"487 ASCII + emoji text (489 units)", scheduleBody("", text487ASCIIPlusEmoji), ""},

		{"unsorted periods", scheduleBody(periodB+","+periodA, ""), "not sorted"},
		{"overlapping periods",
			scheduleBody(periodA+`,{"start":"2014-06-10T00:00:00+09:00","end":"2014-06-12T00:00:00+09:00","items":[{"item":61000000}]}`, ""),
			"overlap"},
		{"period end equals start",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-05T14:00:00+09:00","items":[{"item":60511000}]}`, ""),
			"end must be after start"},
		{"period end before start",
			scheduleBody(`{"start":"2014-06-11T14:00:00+09:00","end":"2014-06-05T14:00:00+09:00","items":[{"item":60511000}]}`, ""),
			"end must be after start"},
		{"period item zero",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":0}]}`, ""),
			"item must not be 0"},
		{"period item over u32",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":4294967296}]}`, ""),
			"does not fit a u32"},
		{"period items missing",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00"}`, ""),
			"must carry 1..10 items"},
		{"period items empty",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[]}`, ""),
			"must carry 1..10 items"},
		{"period items over slot count",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[`+
				`{"item":60511000},{"item":60511001},{"item":60511002},{"item":60511003},{"item":60511004},`+
				`{"item":60511005},{"item":60511006},{"item":60511007},{"item":60511008},{"item":60511009},`+
				`{"item":60511010}]}`, ""),
			"must carry 1..10 items"},
		{"period quantity zero",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"quantity":0}]}`, ""),
			"quantity must not be 0"},
		{"period quantity 255",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"quantity":255}]}`, ""),
			""},
		{"period quantity 256",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"quantity":256}]}`, ""),
			"uint8"},
		{"period start missing",
			scheduleBody(`{"end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000}]}`, ""),
			"chest period start"},
		{"period bad date",
			scheduleBody(`{"start":"2014-06-32T25:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000}]}`, ""),
			"chest period start"},
		{"unknown top-level key",
			`{"chest":{"periods":[]},"obelisk":{"states":[]},"threshold_base":1000}`, "unknown field"},
		{"unknown key in period",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000}],"language":"en"}`, ""),
			"unknown field"},
		{"unknown key in item",
			scheduleBody(`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"language":"en"}]}`, ""),
			"unknown field"},
		{"unknown key in state",
			scheduleBody("", `{"start":"2014-07-22T00:00:00+09:00","end":"2014-08-26T00:00:00+09:00","text":"hi","language":"en"}`),
			"unknown field"},
		{"unsorted states", scheduleBody("", stateB+","+stateA), "not sorted"},
		{"overlapping states",
			scheduleBody("", stateA+`,{"start":"2014-08-01T00:00:00+09:00","end":"2014-09-01T00:00:00+09:00","text":"x"}`),
			"overlap"},
		{"state end equals start",
			scheduleBody("", `{"start":"2014-07-22T00:00:00+09:00","end":"2014-07-22T00:00:00+09:00","text":"x"}`),
			"end must be after start"},
		{"state text empty", scheduleBody("", textEmpty), "UTF-16 units"},
		{"state text 490 runes", scheduleBody("", text490), "UTF-16 units"},
		{"malformed json", `{"chest":`, "unexpected end of JSON input"},
		{"trailing data", scheduleBody(periodA, "") + `{}`, "invalid character"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseSchedule([]byte(tc.body))
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("ParseSchedule accepted input; want error containing %q", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("ParseSchedule error = %q, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSchedule: %v", err)
			}
			if s == nil {
				t.Fatal("ParseSchedule returned a nil schedule")
			}
		})
	}
}

// TestParseScheduleTimes pins the offset handling and the payload fields:
// +09:00 instants decode to the same instant as the equivalent JST wall time,
// and the `\n` escape becomes a real newline.
func TestParseScheduleTimes(t *testing.T) {
	s, err := ParseSchedule([]byte(scheduleBody(periodA, stateA)))
	if err != nil {
		t.Fatal(err)
	}
	jst := time.FixedZone("JST", 9*3600)
	p := s.Chest.Periods[0]
	if want := time.Date(2014, 6, 5, 14, 0, 0, 0, jst); !p.Start.Equal(want) {
		t.Errorf("period start = %v, want %v", p.Start, want)
	}
	if want := time.Date(2014, 6, 11, 14, 0, 0, 0, jst); !p.End.Equal(want) {
		t.Errorf("period end = %v, want %v", p.End, want)
	}
	if len(p.Items) != 1 || p.Items[0].Item != 60511000 {
		t.Errorf("period items = %+v, want one item 60511000", p.Items)
	}
	st := s.Obelisk.States[0]
	if want := time.Date(2014, 7, 22, 0, 0, 0, 0, jst); !st.Start.Equal(want) {
		t.Errorf("state start = %v, want %v", st.Start, want)
	}
	if want := "Seek the land of an ancient king,\nin the Black Gulch, deep below"; st.Text != want {
		t.Errorf("state text = %q, want %q", st.Text, want)
	}
}

// TestChestPeriodQuantity pins the per-item quantity field: absent means the
// shipped event-lot quantity (1), an explicit value decodes, and the lot row's
// byte cannot hold 0 (Validate rejects it; 256 cannot decode into a uint8).
func TestChestPeriodQuantity(t *testing.T) {
	s, err := ParseSchedule([]byte(scheduleBody(periodA, "")))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Chest.Periods[0].Items[0].Quantity; got != 1 {
		t.Errorf("absent quantity = %d, want default 1", got)
	}

	s, err = ParseSchedule([]byte(scheduleBody(
		`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"quantity":3}]}`, "")))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Chest.Periods[0].Items[0].Quantity; got != 3 {
		t.Errorf("explicit quantity = %d, want 3", got)
	}

	// Per-item quantities are independent: the first keeps its explicit value,
	// the second falls back to the default.
	s, err = ParseSchedule([]byte(scheduleBody(
		`{"start":"2014-06-05T14:00:00+09:00","end":"2014-06-11T14:00:00+09:00","items":[{"item":60511000,"quantity":3},{"item":61000000}]}`, "")))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Chest.Periods[0].Items; len(got) != 2 || got[0].Quantity != 3 || got[1].Quantity != 1 {
		t.Errorf("items = %+v, want quantities 3 and 1", got)
	}
}

func TestScheduleDefaults(t *testing.T) {
	c := Default()
	if c.ScheduleMode != ScheduleModeDates {
		t.Errorf("Default().ScheduleMode = %q, want %q", c.ScheduleMode, ScheduleModeDates)
	}
	if c.MajulaEventLockoutCounter != 1000 {
		t.Errorf("Default().MajulaEventLockoutCounter = %d, want 1000", c.MajulaEventLockoutCounter)
	}
	if c.ScheduleFile != "" || c.Schedule != nil {
		t.Error("Default() must leave the schedule off")
	}
}

func TestScheduleModeBadValue(t *testing.T) {
	isolateScheduleEnv(t)
	t.Setenv(scheduleModeKey, "weekly")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "schedule mode") {
		t.Fatalf("Load accepted an unknown schedule mode; error = %v", err)
	}
}

func TestRotationAnchorRules(t *testing.T) {
	t.Run("future anchor refused", func(t *testing.T) {
		isolateScheduleEnv(t)
		t.Setenv(scheduleModeKey, "rotation")
		t.Setenv(replayStartKey, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "future") {
			t.Fatalf("Load accepted a future anchor; error = %v", err)
		}
	})
	t.Run("unparseable anchor refused", func(t *testing.T) {
		isolateScheduleEnv(t)
		t.Setenv(scheduleModeKey, "rotation")
		t.Setenv(replayStartKey, "not-a-time")
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "RFC3339") {
			t.Fatalf("Load accepted an unparseable anchor; error = %v", err)
		}
	})
	t.Run("past anchor accepted", func(t *testing.T) {
		isolateScheduleEnv(t)
		v := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
		t.Setenv(scheduleModeKey, "rotation")
		t.Setenv(replayStartKey, v)
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.ScheduleReplayStart != v {
			t.Errorf("ScheduleReplayStart = %q, want %q", c.ScheduleReplayStart, v)
		}
	})
}

// TestReplayStartIgnoredInDatesMode pins the bad-but-usable convention: a
// dates-mode load with the anchor set succeeds but says out loud that the
// value does not apply.
func TestReplayStartIgnoredInDatesMode(t *testing.T) {
	isolateScheduleEnv(t)
	t.Setenv(scheduleModeKey, "dates")
	t.Setenv(replayStartKey, "2020-01-02T03:04:05+09:00")
	var loadErr error
	warn := captureStderr(t, func() {
		_, loadErr = Load()
	})
	if loadErr != nil {
		t.Fatalf("Load: %v", loadErr)
	}
	if !strings.Contains(warn, replayStartKey) || !strings.Contains(warn, "ignored") {
		t.Errorf("stderr = %q, want a warning naming %s as ignored", warn, replayStartKey)
	}
}

func TestLockoutCounter(t *testing.T) {
	t.Run("zero refused", func(t *testing.T) {
		isolateScheduleEnv(t)
		t.Setenv(counterKey, "0")
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "at least 1") {
			t.Fatalf("Load accepted counter 0; error = %v", err)
		}
	})
	t.Run("default is 1000", func(t *testing.T) {
		isolateScheduleEnv(t)
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.MajulaEventLockoutCounter != 1000 {
			t.Errorf("MajulaEventLockoutCounter = %d, want 1000", c.MajulaEventLockoutCounter)
		}
	})
}

// TestDatesModeHeadroom pins the up-front u16 bound: counter + n must fit
// 0xFFFF in dates mode; rotation thresholds grow with the cycle, so the
// runtime halt is their only backstop and the check does not apply.
func TestDatesModeHeadroom(t *testing.T) {
	dir := t.TempDir()
	sched := filepath.Join(dir, "schedule.json")
	if err := os.WriteFile(sched, []byte(scheduleBody(periodA+","+periodB, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	isolateScheduleEnv(t)
	t.Setenv(scheduleFileKey, sched)
	setChestParamFiles(t, dir)

	t.Run("counter plus periods over u16 refused", func(t *testing.T) {
		t.Setenv(counterKey, "65535") // 65535 + 2 > 65535
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "headroom") {
			t.Fatalf("Load accepted counter 65535 with 2 periods; error = %v", err)
		}
	})
	t.Run("counter plus periods at the cap accepted", func(t *testing.T) {
		t.Setenv(counterKey, "65533") // 65533 + 2 == 65535
		if _, err := Load(); err != nil {
			t.Fatalf("Load refused counter 65533 with 2 periods: %v", err)
		}
	})
	t.Run("rotation skips the headroom check", func(t *testing.T) {
		t.Setenv(scheduleModeKey, "rotation")
		t.Setenv(replayStartKey, "2020-01-02T03:04:05+09:00")
		t.Setenv(counterKey, "65535")
		if _, err := Load(); err != nil {
			t.Fatalf("rotation Load refused: %v", err)
		}
	})
}

func TestScheduleFileLoading(t *testing.T) {
	t.Run("missing file refused", func(t *testing.T) {
		isolateScheduleEnv(t)
		t.Setenv(scheduleFileKey, filepath.Join(t.TempDir(), "absent.json"))
		if _, err := Load(); err == nil {
			t.Fatal("Load accepted a missing schedule file")
		}
	})
	t.Run("bad content refused", func(t *testing.T) {
		isolateScheduleEnv(t)
		p := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(p, []byte(scheduleBody(periodA, "")[:20]), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv(scheduleFileKey, p)
		if _, err := Load(); err == nil {
			t.Fatal("Load accepted a malformed schedule file")
		}
	})
	t.Run("valid file loaded", func(t *testing.T) {
		isolateScheduleEnv(t)
		dir := t.TempDir()
		p := filepath.Join(dir, "good.json")
		if err := os.WriteFile(p, []byte(scheduleBody(periodA+","+periodB, stateA)), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv(scheduleFileKey, p)
		setChestParamFiles(t, dir)
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.Schedule == nil {
			t.Fatal("Schedule is nil after a successful load")
		}
		if len(c.Schedule.Chest.Periods) != 2 || len(c.Schedule.Obelisk.States) != 1 {
			t.Errorf("Schedule = %+v, want 2 periods and 1 state", c.Schedule)
		}
	})
}

// TestBootstrapWritesAnchor: a first rotation boot with no anchor anywhere
// appends the commented line to the env file it used, and the written line
// re-parses to the same instant.
func TestBootstrapWritesAnchor(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "dso.env")
	isolateScheduleEnv(t)
	t.Setenv(envFileKey, envFile)
	t.Setenv(scheduleModeKey, "rotation")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.ScheduleReplayStart == "" {
		t.Fatal("bootstrap left the anchor empty")
	}

	data, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("env file not created: %v", err)
	}
	line := replayStartKey + "=" + c.ScheduleReplayStart
	if !strings.Contains(string(data), line) {
		t.Errorf("env file does not contain %q; got:\n%s", line, data)
	}
	if !strings.Contains(string(data), "#") {
		t.Errorf("env file lacks the explanatory comment; got:\n%s", data)
	}

	// The written line must re-parse from the file to the same value.
	os.Unsetenv(replayStartKey)
	if err := LoadEnvFile(envFile); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(replayStartKey); got != c.ScheduleReplayStart {
		t.Errorf("re-parsed %q, want %q", got, c.ScheduleReplayStart)
	}
	anchor, err := time.Parse(time.RFC3339, c.ScheduleReplayStart)
	if err != nil {
		t.Fatalf("bootstrap anchor %q is not RFC3339: %v", c.ScheduleReplayStart, err)
	}
	if anchor.After(time.Now()) {
		t.Errorf("bootstrap anchor %s is in the future", anchor)
	}
}

// TestBootstrapLeavesExistingAnchor: an anchor already in the env file is
// used as-is and the file is not touched.
func TestBootstrapLeavesExistingAnchor(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "dso.env")
	existing := "# hand-written\n" + replayStartKey + "=2020-01-02T03:04:05+09:00\n"
	if err := os.WriteFile(envFile, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	isolateScheduleEnv(t)
	t.Setenv(envFileKey, envFile)
	t.Setenv(scheduleModeKey, "rotation")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.ScheduleReplayStart != "2020-01-02T03:04:05+09:00" {
		t.Errorf("ScheduleReplayStart = %q, want the file's value", c.ScheduleReplayStart)
	}
	after, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != existing {
		t.Errorf("env file was rewritten; got:\n%s", after)
	}
}

// TestBootstrapRealEnvWins: the real environment beats the file, and when it
// carries the anchor no bootstrap write happens at all.
func TestBootstrapRealEnvWins(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "dso.env")
	isolateScheduleEnv(t)
	t.Setenv(envFileKey, envFile)
	t.Setenv(scheduleModeKey, "rotation")
	t.Setenv(replayStartKey, "2020-01-02T03:04:05+09:00")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.ScheduleReplayStart != "2020-01-02T03:04:05+09:00" {
		t.Errorf("ScheduleReplayStart = %q, want the real environment's value", c.ScheduleReplayStart)
	}
	if _, err := os.Stat(envFile); !os.IsNotExist(err) {
		t.Error("bootstrap wrote the env file even though the real environment carries the anchor")
	}
}

// TestBootstrapWriteFailure: when the env file cannot be written (missing
// parent directory), Load hard-fails and prints the exact line to set. A
// missing parent is used rather than a read-only directory because permission
// bits do not bind a root test run.
func TestBootstrapWriteFailure(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "absent-parent", "dso.env")
	isolateScheduleEnv(t)
	t.Setenv(envFileKey, envFile)
	t.Setenv(scheduleModeKey, "rotation")

	_, err := Load()
	if err == nil {
		t.Fatal("Load succeeded despite the unwritable env file")
	}
	if !strings.Contains(err.Error(), replayStartKey+"=") {
		t.Errorf("error %q does not print the exact line to set", err)
	}
}

// TestBootstrapWithScheduleFile: the bootstrap fires in rotation mode whether
// or not a schedule file is set.
func TestBootstrapWithScheduleFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "dso.env")
	sched := filepath.Join(dir, "schedule.json")
	if err := os.WriteFile(sched, []byte(scheduleBody(periodA, stateA)), 0o644); err != nil {
		t.Fatal(err)
	}
	isolateScheduleEnv(t)
	t.Setenv(envFileKey, envFile)
	t.Setenv(scheduleFileKey, sched)
	t.Setenv(scheduleModeKey, "rotation")
	setChestParamFiles(t, dir)

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Schedule == nil || len(c.Schedule.Chest.Periods) != 1 {
		t.Fatal("schedule file not loaded")
	}
	if c.ScheduleReplayStart == "" {
		t.Fatal("anchor not bootstrapped")
	}
	if _, err := os.Stat(envFile); err != nil {
		t.Errorf("env file not created: %v", err)
	}
}

// ptObeliskText is the Portuguese anomaly text as recovered byte-exact
// (UTF-16BE) from calibration 0107: one line break and a trailing period,
// both of which the research quote missed. The shipped reference schedule
// deliberately does NOT seed it - the schedule serves one text for all
// clients - and the fixture test pins its absence against this constant
// rather than reading calibrations/regulation_0107.bin, so it passes on a
// fresh clone with no operator-extracted data.
const ptObeliskText = "Os gigantes cruzaram os mares,\ntalvez para voltar para casa."

// TestShippedMajulaEventsSchedule loads the
// config/schedules/majula-events-schedule.json fixture (relative to this
// package's directory) and pins its shape: it parses, carries the official
// history's 12 chest periods and 3 obelisk states, the periods are sorted
// and non-overlapping, the PT anomaly line is deliberately absent, and
// every text fits the 489-UTF-16-unit builder cap.
func TestShippedMajulaEventsSchedule(t *testing.T) {
	s, err := LoadSchedule("../../config/schedules/majula-events-schedule.json")
	if err != nil {
		t.Fatalf("shipped schedule failed to load: %v", err)
	}

	if got := len(s.Chest.Periods); got != 12 {
		t.Fatalf("chest periods = %d, want 12", got)
	}
	if got := len(s.Obelisk.States); got != 3 {
		t.Fatalf("obelisk states = %d, want 3", got)
	}

	// Validate is the shared rule set (end > start, sorted, non-overlap,
	// 1..10 items per period, item != 0, quantity != 0, text 1..489 UTF-16
	// units); LoadSchedule already ran it, and the explicit calls below keep
	// the pin independent of that wiring.
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	for i, p := range s.Chest.Periods {
		if !p.End.After(p.Start) {
			t.Errorf("period %d: end %s not after start %s", i, p.End.Format(time.RFC3339), p.Start.Format(time.RFC3339))
		}
		if len(p.Items) == 0 || len(p.Items) > maxChestSlots {
			t.Errorf("period %d: carries %d items, want 1..%d", i, len(p.Items), maxChestSlots)
		}
		for j, it := range p.Items {
			if it.Item == 0 {
				t.Errorf("period %d item %d: item is 0", i, j)
			}
			if it.Quantity == 0 {
				t.Errorf("period %d item %d: quantity is 0", i, j)
			}
		}
		if i > 0 {
			prev := s.Chest.Periods[i-1]
			if p.Start.Before(prev.Start) {
				t.Errorf("periods %d and %d not sorted by start", i-1, i)
			}
			if prev.End.After(p.Start) {
				t.Errorf("periods %d and %d overlap", i-1, i)
			}
		}
	}

	// The fixture's full content, pinned: item ids name-match
	// docs/item-ids-0114.md, quantities come from docs/features.md section 17
	// and tasks/majula-event-chest.md (the official weeks; every other item
	// rests at the default 1). The multi-item periods - the two July weeks
	// (wikidot table) and the four-reskin finale (video-proven simultaneous) -
	// pin every slot, so a dropped reskin or stripped July pair fails here.
	wantChest := map[int][]ChestItem{
		0:  {{Item: 60105000, Quantity: 1}},                                      // Divine Blessing
		1:  {{Item: 60511000, Quantity: 3}},                                      // Petrified Something
		2:  {{Item: 61000000, Quantity: 2}},                                      // Twinkling Titanite
		3:  {{Item: 62060000, Quantity: 5}},                                      // Cracked Red Eye Orb
		4:  {{Item: 60527000, Quantity: 4}},                                      // Bonfire Ascetic
		5:  {{Item: 61100000}, {Item: 61110000}},                                 // Poison Stone, Bleed Stone
		6:  {{Item: 60035000, Quantity: 3}, {Item: 60060000, Quantity: 3}},       // Elizabeth, Wilted Dusk Herb
		7:  {{Item: 50880000, Quantity: 5}},                                      // Smooth & Silky Stone
		8:  {{Item: 5610000}},                                                    // Murakumo reskin
		9:  {{Item: 5620000}},                                                    // Blacksteel Katana reskin
		10: {{Item: 5600000}},                                                    // Longsword reskin
		11: {{Item: 5650000}, {Item: 5610000}, {Item: 5620000}, {Item: 5600000}}, // finale reskins
	}
	for i, want := range wantChest {
		p := s.Chest.Periods[i]
		if len(p.Items) != len(want) {
			t.Errorf("period %d: carries %d items, want %d", i, len(p.Items), len(want))
			continue
		}
		for j, w := range want {
			got := p.Items[j]
			if got.Item != w.Item {
				t.Errorf("period %d item %d: item = %d, want %d", i, j, got.Item, w.Item)
			}
			wantQty := w.Quantity
			if wantQty == 0 {
				wantQty = 1
			}
			if got.Quantity != wantQty {
				t.Errorf("period %d item %d: quantity = %d, want %d", i, j, got.Quantity, wantQty)
			}
		}
	}

	for i, st := range s.Obelisk.States {
		if n := len(utf16.Encode([]rune(st.Text))); n < 1 || n > maxObeliskTextRunes {
			t.Errorf("state %d: text is %d UTF-16 units, want 1..%d", i, n, maxObeliskTextRunes)
		}
		if st.Text == ptObeliskText {
			t.Errorf("state %d seeds the PT 0107 anomaly text: the schedule serves one text for all clients, so the PT-only line must not ship", i)
		}
	}
}
