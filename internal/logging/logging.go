// Package logging configures the process-wide structured logger.
package logging

import (
	"log/slog"
	"os"
	"strings"
)

// New builds a slog.Logger from a level ("debug"/"info"/"warn"/"error") and
// format ("text" or "json"). An unrecognized level still defaults to info, but
// the constructed logger emits a warning naming the offending value so a typo
// is not silent.
func New(level, format string) *slog.Logger {
	lvl, ok := parseLevel(level)
	opts := &slog.HandlerOptions{Level: lvl}
	var h slog.Handler
	if strings.EqualFold(format, "json") {
		h = slog.NewJSONHandler(os.Stderr, opts)
	} else {
		h = slog.NewTextHandler(os.Stderr, opts)
	}
	log := slog.New(h)
	if !ok {
		// The attribute key is "log_level", not "level": slog already emits the
		// record's severity as "level", so re-using that key would print it twice.
		log.Warn("unrecognized log level; defaulting to info", "log_level", level)
	}
	return log
}

// parseLevel maps a level name to a slog.Level. The second result reports
// whether the name was one of the four recognized values; an unknown or empty
// string yields info but false, so the caller can warn that the configured
// value was not recognized. "warning" is accepted as an alias for "warn".
func parseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	case "info":
		return slog.LevelInfo, true
	default:
		return slog.LevelInfo, false
	}
}
