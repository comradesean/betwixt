package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestParseCapFileBareHeaderValues pins the empty-header-value guard in
// parseCapFile. A bare "bytes:" or "index:" line (no value after the colon)
// used to index strings.Fields(val)[0] on an empty slice and panic, crashing
// the whole corpuscheck run over one malformed corpus file. The guard mirrors
// the adjacent opcode case: skip the line, keep parsing the rest of the file.
func TestParseCapFileBareHeaderValues(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bare.txt")
	content := "session:   TESTSESS\n" +
		"direction: c2s\n" +
		"opcode:    0x0397  RequestGetSignList\n" +
		"bytes:\n" +
		"index:\n" +
		"\n" +
		"hex:\n" +
		"0a01\n" +
		"\n" +
		"protobuf:\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cf, err := parseCapFile(p)
	if err != nil {
		t.Fatalf("parseCapFile: %v", err)
	}
	if cf.hasBytes {
		t.Errorf("bare bytes: line set hasBytes (bytesHdr=%d)", cf.bytesHdr)
	}
	if cf.index != 0 {
		t.Errorf("bare index: line set index = %d", cf.index)
	}
	if cf.direction != "c2s" {
		t.Errorf("direction = %q, want c2s", cf.direction)
	}
	if !cf.hasOpcode || cf.opcode != 0x0397 {
		t.Errorf("opcode = %#04x (hasOpcode=%v), want 0x0397", cf.opcode, cf.hasOpcode)
	}
	if len(cf.payload) != 2 || cf.payload[0] != 0x0a || cf.payload[1] != 0x01 {
		t.Errorf("payload = %x, want 0a01", cf.payload)
	}
}

// TestParseCapFileWellFormed is the control for the test above: a fully
// populated header must still parse every field, guard or no guard.
func TestParseCapFileWellFormed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "well.txt")
	content := "session:   TESTSESS\n" +
		"direction: c2s\n" +
		"opcode:    0x0397  RequestGetSignList\n" +
		"bytes:     2\n" +
		"proto-off: 12\n" +
		"index:     42\n" +
		"time:      2026-08-07T04:46:54.537265Z  (1786078014.537266)\n" +
		"\n" +
		"hex:\n" +
		"0a01\n" +
		"\n" +
		"protobuf:\n" +
		"  field 1  varint  10\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cf, err := parseCapFile(p)
	if err != nil {
		t.Fatalf("parseCapFile: %v", err)
	}
	if !cf.hasBytes || cf.bytesHdr != 2 {
		t.Errorf("bytesHdr = %d (hasBytes=%v), want 2", cf.bytesHdr, cf.hasBytes)
	}
	if cf.index != 42 {
		t.Errorf("index = %d, want 42", cf.index)
	}
	if cf.direction != "c2s" {
		t.Errorf("direction = %q, want c2s", cf.direction)
	}
	if !cf.hasOpcode || cf.opcode != 0x0397 {
		t.Errorf("opcode = %#04x (hasOpcode=%v), want 0x0397", cf.opcode, cf.hasOpcode)
	}
	if len(cf.payload) != 2 || cf.payload[0] != 0x0a || cf.payload[1] != 0x01 {
		t.Errorf("payload = %x, want 0a01", cf.payload)
	}
}

// truncFixture writes the five header-sanity fixture files into dir and
// returns their paths keyed by case name. The bucket they live in is a real
// schema-mapped name (0x0397_RequestGetSignList), so checkBucket reaches
// checkFile for all of them instead of short-circuiting on skip-noschema.
func truncFixture(t *testing.T, dir string) map[string]string {
	t.Helper()
	const hdr = "session:   TESTSESS\n" +
		"direction: s2c\n" +
		"proto-off: 28\n" +
		"time:      2026-08-07T04:00:00.000000Z  (1786075200.000000)\n"
	files := map[string]string{
		// (a) header claims 42 bytes, hex section empty: truncated file.
		"truncated.txt": hdr +
			"opcode:    0x0397  RequestGetSignList\n" +
			"bytes:     42\n" +
			"index:     1\n" +
			"\n" +
			"hex:\n" +
			"\n" +
			"protobuf:\n",
		// (b) bytes: 0 with an empty hex section: the common empty-response
		// case; header agrees, so still skip-empty.
		"zero.txt": hdr +
			"opcode:    0x0397  RequestGetSignList\n" +
			"bytes:     0\n" +
			"index:     2\n" +
			"\n" +
			"hex:\n" +
			"\n" +
			"protobuf:\n",
		// (c) no bytes line at all with an empty hex section: nothing to
		// disagree with, still skip-empty.
		"nobylines.txt": hdr +
			"opcode:    0x0397  RequestGetSignList\n" +
			"index:     3\n" +
			"\n" +
			"hex:\n" +
			"\n" +
			"protobuf:\n",
		// (d) empty payload but the opcode line disagrees with the bucket:
		// the opcode check must run for empty files too.
		"opcode.txt": hdr +
			"opcode:    0x9999  SomeOtherMessage\n" +
			"bytes:     0\n" +
			"index:     4\n" +
			"\n" +
			"hex:\n" +
			"\n" +
			"protobuf:\n",
		// (e) header claims 7 bytes and there is no hex section at all:
		// payload missing rather than empty.
		"nohex.txt": hdr +
			"opcode:    0x0397  RequestGetSignList\n" +
			"bytes:     7\n" +
			"index:     5\n",
	}
	paths := make(map[string]string, len(files))
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		paths[name] = p
	}
	return paths
}

// TestCheckFileTruncatedPayload pins the fix that a file whose header claims
// bytes but whose hex section is empty or missing is reported as warn-header,
// not silently skipped as skip-empty. Before the fix, the empty-payload early
// return ran before the header-sanity checks, so a truncated corpus file
// passed the CI gate with zero warnings — the exact class of corruption the
// tool exists to catch.
func TestCheckFileTruncatedPayload(t *testing.T) {
	schemas, _ := schemaLookup()
	md, ok := schemas["RequestGetSignList"]
	if !ok {
		t.Fatal("schemaLookup has no RequestGetSignList; the fixture bucket would be meaningless")
	}
	const bucket = "0x0397_RequestGetSignList"
	paths := truncFixture(t, t.TempDir())

	cases := []struct {
		file                   string
		wantStatus, wantDetail string
	}{
		{"truncated.txt", "warn-header", "header says 42 bytes, payload is 0"},
		{"zero.txt", "skip-empty", ""},
		{"nobylines.txt", "skip-empty", ""},
		{"opcode.txt", "warn-header", "file opcode 0x9999 disagrees with bucket 0x0397"},
		{"nohex.txt", "warn-header", "header says 7 bytes, payload is 0"},
	}
	for _, tc := range cases {
		got := checkFile(bucket, paths[tc.file], md, true, 0x0397)
		if got.Status != tc.wantStatus {
			t.Errorf("%s: status = %q, want %q (detail %q)", tc.file, got.Status, tc.wantStatus, got.Detail)
			continue
		}
		if tc.wantDetail != "" && got.Detail != tc.wantDetail {
			t.Errorf("%s: detail = %q, want %q", tc.file, got.Detail, tc.wantDetail)
		}
		if tc.wantStatus == "skip-empty" && got.Detail != "" {
			t.Errorf("%s: skip-empty with detail %q, want none", tc.file, got.Detail)
		}
	}
}

// TestCheckBucketTruncatedFixture pins the same behavior one level up: a
// bucket directory containing truncated files tallies them as warn-header
// (and lists them in Failures, where the text report shows them), while the
// genuinely consistent empty files still count as skip-empty.
func TestCheckBucketTruncatedFixture(t *testing.T) {
	schemas, _ := schemaLookup()
	root := t.TempDir()
	const bname = "0x0397_RequestGetSignList"
	if err := os.MkdirAll(filepath.Join(root, bname), 0o755); err != nil {
		t.Fatal(err)
	}
	truncFixture(t, filepath.Join(root, bname))

	br := checkBucket(root, bname, schemas, false)
	if br.Files != 5 {
		t.Errorf("Files = %d, want 5", br.Files)
	}
	if br.WarnHeader != 3 {
		t.Errorf("WarnHeader = %d, want 3 (truncated, opcode-disagree, missing-hex)", br.WarnHeader)
	}
	if br.SkipEmpty != 2 {
		t.Errorf("SkipEmpty = %d, want 2 (zero, no-bytes-line)", br.SkipEmpty)
	}
	if br.Pass != 0 || br.FailDecode != 0 || br.FailRT != 0 || br.FailUnknown != 0 {
		t.Errorf("unexpected pass/fail counts: pass=%d dec=%d rt=%d unk=%d", br.Pass, br.FailDecode, br.FailRT, br.FailUnknown)
	}
	if len(br.Failures) != 3 {
		t.Errorf("Failures = %d entries, want 3 (warn-header files are listed)", len(br.Failures))
	}
}

// TestScanWireTagsHostileLength pins the unsigned bounds fix in scanWireTags.
// A 10-byte length varint encodes up to 2^64-1; for any ln >= 2^63 the old
// signed check i+n+int(ln) > len(b) passed (int(ln) is negative), and the walk
// then advanced i below zero and sliced out of range. The fix compares ln
// against the unsigned remaining length, which also rejects every ln >= 2^63
// and is arithmetically identical to the old check for well-formed payloads.
func TestScanWireTagsHostileLength(t *testing.T) {
	hostile263 := []byte{0x0A, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01} // length 2^63
	hostileMax := []byte{0x0A, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01} // length 2^64-1
	for _, b := range [][]byte{hostile263, hostileMax} {
		if tags := scanWireTags(b); len(tags) != 0 {
			t.Errorf("scanWireTags(%x) = %v, want no tags", b, tags)
		}
	}
	// A valid prefix walked before the hostile field must still come back:
	// the caller uses whatever prefix was walked.
	prefix := append([]byte{0x10, 0x01}, hostile263...)
	tags := scanWireTags(prefix)
	if len(tags) != 1 || tags[0].field != 2 || tags[0].wire != 0 || tags[0].end != 2 {
		t.Errorf("scanWireTags(prefix) = %+v, want one field-2 varint tag ending at byte 2", tags)
	}
	// Honest truncation is still rejected exactly as before: a length that
	// simply runs past the buffer ends the walk without a tag.
	if tags := scanWireTags([]byte{0x0A, 0x05, 0x01}); len(tags) != 0 {
		t.Errorf("scanWireTags(honest truncation) = %v, want no tags", tags)
	}
}
