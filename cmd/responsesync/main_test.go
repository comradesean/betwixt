package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestWalkPayloadHostileLength pins the unsigned bounds fix in
// walkDelimitedAndGroups (wire 2). A 10-byte length varint encodes up to
// 2^64-1; for any ln >= 2^63 the old signed check *i+n+int(ln) > len(b)
// passed (int(ln) is negative) and the b[*i : *i+int(ln)] slice panicked.
// The walk must instead report a malformed event and stop.
func TestWalkPayloadHostileLength(t *testing.T) {
	cases := map[string][]byte{
		"2^63":   {0x0A, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01},
		"2^64-1": {0x0A, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01},
	}
	for name, b := range cases {
		var evs []walkEvent
		walkPayload(b, nil, "", 0, &evs)
		if len(evs) != 1 || evs[0].cat != "malformed" {
			t.Errorf("walkPayload(%s): events = %+v, want exactly one malformed", name, evs)
		}
	}
	// An honest length-delimited field still walks cleanly.
	var evs []walkEvent
	walkPayload([]byte{0x0A, 0x02, 0xAA, 0xBB}, nil, "", 0, &evs)
	if len(evs) != 1 || evs[0].cat != "unknown-field" || evs[0].num != 1 {
		t.Errorf("walkPayload(well-formed): events = %+v, want one unknown-field num 1", evs)
	}
}

// TestGroupEndHostileLength pins the same fix in this package's groupEnd:
// the wire-2 case's signed check passed for ln >= 2^63, i went negative, and
// the loop's next uvarint(b[i:]) sliced out of range.
func TestGroupEndHostileLength(t *testing.T) {
	b263 := []byte{0x0B, 0x12, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}
	if end, ok := groupEnd(b263, 1, 1); ok || end != 0 {
		t.Errorf("groupEnd(2^63 length) = (%d, %v), want (0, false)", end, ok)
	}
	bMax := []byte{0x0B, 0x12, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01}
	if end, ok := groupEnd(bMax, 1, 1); ok || end != 0 {
		t.Errorf("groupEnd(2^64-1 length) = (%d, %v), want (0, false)", end, ok)
	}
	// A well-formed nested group still closes.
	good := []byte{0x0B, 0x12, 0x02, 0xAA, 0xBB, 0x0C}
	if end, ok := groupEnd(good, 1, 1); !ok || end != 5 {
		t.Errorf("groupEnd(well-formed) = (%d, %v), want (5, true)", end, ok)
	}
}

// TestAggToOutFindCap pins the aggToOut contract the JSON truncation fix
// relies on: 0 means no cap (the -json path passes 0 so the report carries
// every finding), a positive cap truncates and reports how many kinds were
// omitted.
func TestAggToOutFindCap(t *testing.T) {
	a := newTypeAgg(0x0397, "RequestGetSignList")
	for i := 1; i <= 5; i++ {
		a.addFinding("unknown-field", "", uint64(i), "detail", "sample", "file.txt")
	}
	if len(a.findings) != 5 {
		t.Fatalf("fixture built %d distinct findings, want 5", len(a.findings))
	}
	to := aggToOut(a, 0)
	if len(to.Findings) != 5 || to.FindingsTrunc != 0 {
		t.Errorf("aggToOut(a, 0): %d findings, trunc %d; want 5/0", len(to.Findings), to.FindingsTrunc)
	}
	to = aggToOut(a, 2)
	if len(to.Findings) != 2 || to.FindingsTrunc != 3 {
		t.Errorf("aggToOut(a, 2): %d findings, trunc %d; want 2/3", len(to.Findings), to.FindingsTrunc)
	}
}

// TestSessionScopedCounts pins the -session fix end-to-end: with -session,
// the report's responses/requests/sessions counts must describe the filtered
// scope, not the corpus. Before the fix, Responses/Requests were taken from
// the corpus-wide slices while grouping and pairing were already filtered,
// so a one-session run reported the whole corpus next to a filtered pairing
// count — and the text report's "paired by index X/Y" divided the filtered
// numerator by the corpus-wide denominator.
//
// The test builds the binary and runs it against a synthetic two-session
// corpus. Each session has one c2s request (in a schema-mapped bucket) and
// one s2c response; the response MUST live under 0x0000_unknown, the only
// bucket whose s2c files count as responses (s2c files elsewhere are scan
// anomalies). Empty payloads keep the run at exit 0.
func TestSessionScopedCounts(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	root := t.TempDir()
	mk := func(bucket, name, content string) {
		t.Helper()
		dir := filepath.Join(root, bucket)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reqFile := func(session string, index int) string {
		return "session:   " + session + "\n" +
			"direction: c2s\n" +
			"opcode:    0x0397  RequestGetSignList\n" +
			"bytes:     0\n" +
			"proto-off: 12\n" +
			"index:     " + strconv.Itoa(index) + "\n" +
			"time:      2026-08-07T04:00:00.000000Z  (1786075200.000000)\n" +
			"\n" +
			"hex:\n" +
			"\n" +
			"protobuf:\n"
	}
	respFile := func(session string, index int) string {
		return "session:   " + session + "\n" +
			"direction: s2c\n" +
			"opcode:    0x0000  unknown\n" +
			"bytes:     0\n" +
			"proto-off: 28\n" +
			"index:     " + strconv.Itoa(index) + "\n" +
			"replies-to: 0x0397  RequestGetSignList\n" +
			"time:      2026-08-07T04:00:00.100000Z  (1786075200.100000)\n" +
			"\n" +
			"hex:\n" +
			"\n" +
			"protobuf:\n"
	}
	// Sequence suffixes are the global ingest order; the request must precede
	// its response within the session.
	mk("0x0397_RequestGetSignList", "SESSA_c2s_0001.txt", reqFile("SESSA", 101))
	mk("0x0000_unknown", "SESSA_s2c_0002.txt", respFile("SESSA", 101))
	mk("0x0397_RequestGetSignList", "SESSB_c2s_0003.txt", reqFile("SESSB", 202))
	mk("0x0000_unknown", "SESSB_s2c_0004.txt", respFile("SESSB", 202))

	bin := filepath.Join(t.TempDir(), "responsesync")
	build := exec.Command(goBin, "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	run := func(args ...string) syncOut {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"-dir", root, "-json"}, args...)...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("responsesync %v: %v\nstderr: %s", args, err, stderr.String())
		}
		var out syncOut
		if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil {
			t.Fatalf("decode JSON: %v\noutput: %s", err, stdout.String())
		}
		return out
	}

	full := run()
	if full.Responses != 2 || full.Requests != 2 || full.Sessions != 2 {
		t.Errorf("unfiltered: responses=%d requests=%d sessions=%d, want 2/2/2",
			full.Responses, full.Requests, full.Sessions)
	}
	if full.Paired != 2 {
		t.Errorf("unfiltered: paired=%d, want 2", full.Paired)
	}
	filtered := run("-session", "SESSA")
	if filtered.Responses != 1 || filtered.Requests != 1 || filtered.Sessions != 1 {
		t.Errorf("filtered: responses=%d requests=%d sessions=%d, want 1/1/1",
			filtered.Responses, filtered.Requests, filtered.Sessions)
	}
	if filtered.Paired != 1 {
		t.Errorf("filtered: paired=%d, want 1", filtered.Paired)
	}
	// The pairing denominator is out.Responses: numerator and denominator
	// must describe the same scope.
	if filtered.Paired != filtered.Responses {
		t.Errorf("filtered: paired=%d but responses=%d — scopes diverge", filtered.Paired, filtered.Responses)
	}
}
