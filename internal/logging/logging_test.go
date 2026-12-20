package logging

import (
	"log/slog"
	"testing"
)

// TestParseLevel pins the contract that makes New's startup warning
// trustworthy: the four documented names parse, "warning" is accepted as an
// alias for "warn", case and surrounding whitespace are tolerated, and
// anything else yields info with false so the caller can name the offending
// value instead of failing silently.
func TestParseLevel(t *testing.T) {
	for _, tc := range []struct {
		in     string
		want   slog.Level
		wantOK bool
	}{
		{"debug", slog.LevelDebug, true},
		{"info", slog.LevelInfo, true},
		{"warn", slog.LevelWarn, true},
		{"error", slog.LevelError, true},
		{"warning", slog.LevelWarn, true},
		{"WARN", slog.LevelWarn, true},
		{" info ", slog.LevelInfo, true},
		{"warnning", slog.LevelInfo, false},
		{"", slog.LevelInfo, false},
		{"debug2", slog.LevelInfo, false},
	} {
		got, ok := parseLevel(tc.in)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("parseLevel(%q) = (%v, %v), want (%v, %v)",
				tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}
