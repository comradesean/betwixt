package netdebug

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
)

// syncBuffer is a bytes.Buffer whose writes and reads are mutually excluded.
// A wrapped conn can log from any goroutine that touches it, and an
// unsynchronized buffer is a data race; these tests run under -race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// writeThroughWrapped writes payload through a wrapped end of a net.Pipe at
// the given level and returns everything the logger emitted. net.Pipe is
// synchronous, so a reader goroutine drains the other end while the write
// completes.
func writeThroughWrapped(t *testing.T, level slog.Level, payload []byte) string {
	t.Helper()

	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: level}))
	p1, p2 := net.Pipe()
	wrapped := Wrap(p1, log)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.ReadFull(p2, make([]byte, len(payload)))
	}()
	n, err := wrapped.Write(payload)
	if err != nil {
		t.Fatalf("Write through wrapped conn: %v", err)
	}
	if n != len(payload) {
		t.Fatalf("Write returned n = %d, want %d", n, len(payload))
	}
	<-done
	return logs.String()
}

// hexdumpLine returns the single record whose msg is "hexdump". TextHandler
// escapes newlines in quoted values, so one record is one line.
func hexdumpLine(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "msg=hexdump") {
			return line
		}
	}
	t.Fatalf("no hexdump record in output:\n%s", out)
	return ""
}

// TestSummaryAtInfoNoHexdump pins the capture/emission split: at info a Write
// produces the one-line "raw send" summary, and the hexdump record — a Debug
// record — stays below the cutoff.
func TestSummaryAtInfoNoHexdump(t *testing.T) {
	out := writeThroughWrapped(t, slog.LevelInfo, []byte("hello"))
	if !strings.Contains(out, `msg="raw send"`) {
		t.Errorf("info-level output has no 'raw send' summary:\n%s", out)
	}
	if strings.Contains(out, "hexdump") {
		t.Errorf("info-level output contains a hexdump record; it must be Debug:\n%s", out)
	}
}

// TestHexdumpAtDebug pins the record shape: one Debug record carrying bytes,
// shown, truncated and hex attributes, with a stable msg=hexdump grep token.
func TestHexdumpAtDebug(t *testing.T) {
	out := writeThroughWrapped(t, slog.LevelDebug, []byte("hello"))
	if !strings.Contains(out, `msg="raw send"`) {
		t.Errorf("debug-level output has no 'raw send' summary:\n%s", out)
	}
	line := hexdumpLine(t, out)
	for _, want := range []string{"bytes=5", "shown=5", "truncated=false", "hex="} {
		if !strings.Contains(line, want) {
			t.Errorf("hexdump record lacks %s: %s", want, line)
		}
	}
}

// TestOversizedWriteTruncates pins the 512-byte cap: an oversized write still
// logs one record, with truncated=true and shown capped at 512 while bytes
// reports the true length.
func TestOversizedWriteTruncates(t *testing.T) {
	out := writeThroughWrapped(t, slog.LevelDebug, bytes.Repeat([]byte("x"), 600))
	line := hexdumpLine(t, out)
	for _, want := range []string{"bytes=600", "shown=512", "truncated=true"} {
		if !strings.Contains(line, want) {
			t.Errorf("hexdump record lacks %s: %s", want, line)
		}
	}
}
