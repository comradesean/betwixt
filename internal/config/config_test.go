package config

import (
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
