// corpuscheck replays the message corpus against the protobuf schemas and
// reports, bucket by bucket, whether every captured payload is fully described
// by its schema.
//
// For each file under -dir (default "corpus") the payload is decoded against
// the schema message its bucket is named after, re-encoded, and compared
// byte-for-byte with the capture. Byte equality means the schema describes
// every field that was sent, with the same field numbers, wire types, order
// and varint encodings the game used — the strongest cheap check available
// without knowing field semantics. A mismatch is a schema gap, a non-canonical
// encoding in the capture, or a wrong bucket mapping, and the failure detail
// says which by pointing at the first diverging byte.
//
// Buckets are skipped when they carry no schema name (0x0000_unknown — server
// replies with no opcode in the header — and the PUSH_*_unknown buckets of
// un-reversed pushes). Schema messages with zero fields are whitelisted, not
// failed: they are intentional placeholders for unreversed opcodes and have
// nothing to round-trip.
//
// Statuses per file:
//
//	pass            decoded and re-encoded byte-identically, nothing unknown
//	fail-decode     payload does not parse as the schema message
//	fail-roundtrip  parsed, but the re-encode differs from the capture
//	fail-unknown    payload carries fields the schema does not declare (the
//	                generic encoder retains those verbatim, so a byte-identical
//	                round-trip alone would let them through)
//	skip-empty      zero-byte payload and header agrees; nothing to check
//	skip-noschema   bucket has no schema mapping
//	whitelist       schema message is an empty placeholder
//
// plus header warnings (the "bytes:" line disagreeing with the payload —
// including a payload that is empty or missing while the header claims bytes —
// or the file's opcode disagreeing with its bucket) counted separately.
//
// Usage:
//
//	go run ./cmd/dsotool corpuscheck [-dir corpus] [-bucket NAME]... [-json]
//	    [-maxfail N] [-v]
//
// Exits 1 when any file fails, 0 otherwise, so it can gate CI.
//
// See docs/corpuscheck.md for what the output means and what the check does
// NOT cover (nested byte blobs, and the response payloads parked in
// 0x0000_unknown).
package main

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	ds2datapb "github.com/sstreight/dso/internal/proto/ds2datapb"
	ds2pb "github.com/sstreight/dso/internal/proto/ds2pb"
	sharedpb "github.com/sstreight/dso/internal/proto/sharedpb"
)

func cmdCorpusCheck(args []string) error {
	fs := flag.NewFlagSet("corpuscheck", flag.ExitOnError)
	dir := fs.String("dir", "corpus", "corpus root: directory of bucket directories")
	var buckets bucketFilter
	fs.Var(&buckets, "bucket", "only check buckets whose directory name contains this (repeatable)")
	maxFail := fs.Int("maxfail", 25, "how many failing files to list in the text report")
	asJSON := fs.Bool("json", false, "emit a JSON report on stdout instead of the text report")
	verbose := fs.Bool("v", false, "print every file's result as it is checked (stderr)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	schemas, dupes := schemaLookup()

	entries, err := os.ReadDir(*dir)
	if err != nil {
		return fmt.Errorf("corpuscheck: %w", err)
	}
	var bucketNames []string
	for _, e := range entries {
		if e.IsDir() {
			bucketNames = append(bucketNames, e.Name())
		}
	}
	sort.Strings(bucketNames)

	report := checkReport{Dir: *dir}
	for _, bname := range bucketNames {
		if !buckets.match(bname) {
			continue
		}
		report.Buckets = append(report.Buckets, checkBucket(*dir, bname, schemas, *verbose))
	}
	for i := range report.Buckets {
		report.Tally(&report.Buckets[i])
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if len(dupes) > 0 {
			report.SchemaDuplicates = dupes
		}
		if err := enc.Encode(report); err != nil {
			return fmt.Errorf("corpuscheck: %w", err)
		}
	} else {
		printCheckReport(report, dupes, *maxFail)
	}

	if report.Totals.FailDecode+report.Totals.FailRoundtrip+report.Totals.FailUnknown > 0 {
		os.Exit(1)
	}
	return nil
}

// schemaLookup maps every top-level message name across the three generated
// schema files to its descriptor. Bucket directory names carry the schema
// message name, and the mapping is exact (tmp/proto-corpus/00-coverage.md),
// but names are matched here at run time so a renamed bucket cannot silently
// check nothing.
func schemaLookup() (map[string]protoreflect.MessageDescriptor, []string) {
	files := []protoreflect.FileDescriptor{
		ds2pb.File_DS2_Frpg2RequestMessage_proto,
		sharedpb.File_Shared_Frpg2RequestMessage_proto,
		ds2datapb.File_DS2_Frpg2PlayerData_proto,
	}
	m := make(map[string]protoreflect.MessageDescriptor)
	var dupes []string
	for _, f := range files {
		for i := 0; i < f.Messages().Len(); i++ {
			md := f.Messages().Get(i)
			name := string(md.Name())
			if _, ok := m[name]; ok {
				dupes = append(dupes, name)
				continue
			}
			m[name] = md
		}
	}
	return m, dupes
}

// bucketFilter is a repeatable -bucket flag.
type bucketFilter []string

func (b *bucketFilter) String() string { return strings.Join(*b, ",") }
func (b *bucketFilter) Set(v string) error {
	*b = append(*b, v)
	return nil
}
func (b bucketFilter) match(name string) bool {
	if len(b) == 0 {
		return true
	}
	for _, s := range b {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

// parseBucketDir splits a bucket directory name into its parts: an optional
// PUSH_ marker, the 0xNNNN opcode, and the trailing schema message name
// (empty for the unknown buckets).
func parseBucketDir(name string) (opcode uint32, hasOp bool, msgName string, push bool) {
	rest := name
	if strings.HasPrefix(rest, "PUSH_") {
		push = true
		rest = rest[len("PUSH_"):]
	}
	if len(rest) >= 6 && rest[:2] == "0x" {
		if op, err := strconv.ParseUint(rest[2:6], 16, 32); err == nil {
			opcode, hasOp = uint32(op), true
			rest = rest[6:]
		}
	}
	rest = strings.TrimPrefix(rest, "_")
	if rest != "" && rest != "unknown" {
		msgName = rest
	}
	return opcode, hasOp, msgName, push
}

type bucketReport struct {
	Name        string       `json:"name"`
	Opcode      string       `json:"opcode,omitempty"`
	Push        bool         `json:"push,omitempty"`
	Schema      string       `json:"schema,omitempty"`
	Files       int          `json:"files"`
	Pass        int          `json:"pass"`
	FailDecode  int          `json:"fail_decode"`
	FailRT      int          `json:"fail_roundtrip"`
	FailUnknown int          `json:"fail_unknown"`
	SkipEmpty   int          `json:"skip_empty"`
	SkipNoSche  int          `json:"skip_noschema"`
	Whitelist   int          `json:"whitelist"`
	WarnHeader  int          `json:"warn_header"`
	Failures    []fileResult `json:"failures,omitempty"`
}

type fileResult struct {
	Bucket    string `json:"bucket"`
	File      string `json:"file"`
	Status    string `json:"status"`
	Bytes     int    `json:"bytes"`
	Direction string `json:"direction,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type checkReport struct {
	Dir              string         `json:"dir"`
	SchemaDuplicates []string       `json:"schema_duplicate_names,omitempty"`
	Buckets          []bucketReport `json:"buckets"`
	Totals           tally          `json:"totals"`
}

type tally struct {
	Files         int `json:"files"`
	Pass          int `json:"files_pass"`
	FailDecode    int `json:"fail_decode"`
	FailRoundtrip int `json:"fail_roundtrip"`
	FailUnknown   int `json:"fail_unknown"`
	SkipEmpty     int `json:"skip_empty"`
	SkipNoSchema  int `json:"skip_noschema"`
	Whitelist     int `json:"whitelist"`
	WarnHeader    int `json:"warn_header"`
}

func (t *tally) add(b *bucketReport) {
	t.Files += b.Files
	t.Pass += b.Pass
	t.FailDecode += b.FailDecode
	t.FailRoundtrip += b.FailRT
	t.FailUnknown += b.FailUnknown
	t.SkipEmpty += b.SkipEmpty
	t.SkipNoSchema += b.SkipNoSche
	t.Whitelist += b.Whitelist
	t.WarnHeader += b.WarnHeader
}

func (r *checkReport) Tally(b *bucketReport) { r.Totals.add(b) }

// checkBucket validates every file in one bucket against its schema message.
func checkBucket(root, bname string, schemas map[string]protoreflect.MessageDescriptor, verbose bool) bucketReport {
	opcode, hasOp, msgName, push := parseBucketDir(bname)
	br := bucketReport{Name: bname, Push: push}
	if hasOp {
		br.Opcode = fmt.Sprintf("%#04x", opcode)
	}

	dir := filepath.Join(root, bname)
	ents, err := os.ReadDir(dir)
	if err != nil {
		br.Failures = append(br.Failures, fileResult{
			Bucket: bname, File: ".", Status: "error", Detail: err.Error(),
		})
		br.Files = 1
		br.FailDecode = 1
		return br
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	br.Files = len(names)

	// No schema name (0x0000_unknown, PUSH_*_unknown): nothing to check.
	if msgName == "" {
		br.SkipNoSche = len(names)
		if verbose {
			fmt.Fprintf(os.Stderr, "%s: %d files skipped (no schema mapping)\n", bname, len(names))
		}
		return br
	}
	md, ok := schemas[msgName]
	if !ok {
		br.SkipNoSche = len(names)
		if verbose {
			fmt.Fprintf(os.Stderr, "%s: %d files skipped (no schema message named %q)\n", bname, len(names), msgName)
		}
		return br
	}
	br.Schema = string(md.FullName())

	// Empty schema message: an intentional placeholder for an unreversed
	// opcode. Whitelisted — there is nothing to round-trip against.
	if md.Fields().Len() == 0 {
		br.Whitelist = len(names)
		if verbose {
			fmt.Fprintf(os.Stderr, "%s: %d files whitelisted (empty schema %s)\n", bname, len(names), msgName)
		}
		return br
	}

	for _, n := range names {
		res := checkFile(bname, filepath.Join(dir, n), md, hasOp, opcode)
		switch res.Status {
		case "pass":
			br.Pass++
		case "fail-decode", "error":
			// "error" covers files that could not be read or parsed at all
			// (bad hex line, unreadable file). Counted with the decode
			// failures so a broken file can never vanish from the tallies
			// or pass the exit gate silently.
			br.FailDecode++
			br.Failures = append(br.Failures, res)
		case "fail-roundtrip":
			br.FailRT++
			br.Failures = append(br.Failures, res)
		case "fail-unknown":
			br.FailUnknown++
			br.Failures = append(br.Failures, res)
		case "skip-empty":
			br.SkipEmpty++
		case "warn-header":
			br.WarnHeader++
			br.Failures = append(br.Failures, res)
		}
		if verbose {
			line := fmt.Sprintf("%s/%s: %s", bname, n, res.Status)
			if res.Detail != "" {
				line += " — " + res.Detail
			}
			fmt.Fprintln(os.Stderr, line)
		}
	}
	return br
}

// checkFile decodes one capture file's payload against md, re-encodes it, and
// compares. It also sanity-checks the file's own header against the payload.
func checkFile(bname, path string, md protoreflect.MessageDescriptor, bucketHasOp bool, bucketOp uint32) fileResult {
	res := fileResult{Bucket: bname, File: path}
	cf, err := parseCapFile(path)
	if err != nil {
		res.Status = "error"
		res.Detail = err.Error()
		return res
	}
	res.Bytes = len(cf.payload)
	res.Direction = cf.direction

	// Header sanity: the bytes line and the opcode line must agree with what
	// is actually on disk. Disagreement means the corpus writer and the file
	// disagree, which is worth knowing before trusting any result. Computed
	// before the empty-payload early return so a truncated file — header
	// claims bytes, hex section empty or missing — is reported, not skipped.
	var warns []string
	if cf.hasBytes && cf.bytesHdr != len(cf.payload) {
		warns = append(warns, fmt.Sprintf("header says %d bytes, payload is %d", cf.bytesHdr, len(cf.payload)))
	}
	if bucketHasOp && cf.hasOpcode && cf.opcode != bucketOp {
		warns = append(warns, fmt.Sprintf("file opcode %#04x disagrees with bucket %#04x", cf.opcode, bucketOp))
	}

	if len(cf.payload) == 0 {
		if len(warns) > 0 {
			res.Status = "warn-header"
			res.Detail = strings.Join(warns, "; ")
			return res
		}
		res.Status = "skip-empty"
		return res
	}

	// Decode against the schema, then re-encode and compare.
	dyn := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(cf.payload, dyn); err != nil {
		res.Status = "fail-decode"
		res.Detail = err.Error()
		if len(warns) > 0 {
			res.Detail += "; " + strings.Join(warns, "; ")
		}
		return res
	}
	// Deterministic is required, not a nicety: the generic (non-generated)
	// marshal path visits a dynamicpb message's fields in randomized map
	// order, so a plain proto.Marshal round-trips different bytes on every
	// run. Deterministic forces field-number order — the canonical encoding
	// a schema is supposed to produce.
	reenc, err := proto.MarshalOptions{Deterministic: true}.Marshal(dyn)
	if err != nil {
		res.Status = "error"
		res.Detail = "re-encode failed: " + err.Error()
		return res
	}
	identical := string(reenc) == string(cf.payload)

	// Unknown fields are a schema gap even when the round-trip is
	// byte-identical: the generic encoder retains undecclared fields
	// verbatim, so a payload whose extra fields sit at the end in canonical
	// position would otherwise pass while the schema describes only part of
	// it. Report the field numbers the unknown bytes carry.
	if unk := dyn.ProtoReflect().GetUnknown(); len(unk) > 0 {
		res.Status = "fail-unknown"
		detail := fmt.Sprintf("%d bytes the schema does not declare", len(unk))
		if nums := unknownFieldNumbers(unk); len(nums) > 0 {
			detail += fmt.Sprintf(" (fields %v)", nums)
		}
		if identical {
			detail += "; round-trip byte-identical (unknowns retained verbatim)"
		} else {
			detail += "; " + describeRoundtripDiff(cf.payload, reenc, md, unk)
		}
		res.Detail = detail
		return res
	}

	if !identical {
		res.Status = "fail-roundtrip"
		res.Detail = describeRoundtripDiff(cf.payload, reenc, md, nil)
		return res
	}
	if len(warns) > 0 {
		res.Status = "warn-header"
		res.Detail = strings.Join(warns, "; ")
		return res
	}
	res.Status = "pass"
	return res
}

// unknownFieldNumbers scans the retained-unknown bytes for their top-level
// field numbers, for the failure detail. Best-effort: stops at the first byte
// it cannot consume.
func unknownFieldNumbers(unk []byte) []uint64 {
	var nums []uint64
	seen := make(map[uint64]bool)
	for _, t := range scanWireTags(unk) {
		if !seen[t.field] {
			seen[t.field] = true
			nums = append(nums, t.field)
		}
	}
	return nums
}

// capFile is one parsed corpus file: the header fields plus the raw payload
// from the hex section.
type capFile struct {
	direction string
	opcode    uint32
	hasOpcode bool
	bytesHdr  int
	hasBytes  bool
	index     uint32
	payload   []byte
}

func parseCapFile(path string) (*capFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &capFile{}
	inHex := false
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if inHex {
			if trimmed == "protobuf:" || trimmed == "" {
				if trimmed == "protobuf:" {
					break
				}
				continue
			}
			b, err := hex.DecodeString(trimmed)
			if err != nil {
				return nil, fmt.Errorf("bad hex in payload section: %w", err)
			}
			f.payload = append(f.payload, b...)
			continue
		}
		if trimmed == "hex:" {
			inHex = true
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		switch key {
		case "direction":
			f.direction = val
		case "opcode":
			if fields := strings.Fields(val); len(fields) > 0 {
				if op, err := strconv.ParseUint(strings.TrimPrefix(fields[0], "0x"), 16, 32); err == nil {
					f.opcode, f.hasOpcode = uint32(op), true
				}
			}
		case "bytes":
			if fields := strings.Fields(val); len(fields) > 0 {
				if n, err := strconv.Atoi(fields[0]); err == nil {
					f.bytesHdr, f.hasBytes = n, true
				}
			}
		case "index":
			if fields := strings.Fields(val); len(fields) > 0 {
				if n, err := strconv.ParseUint(fields[0], 10, 32); err == nil {
					f.index = uint32(n)
				}
			}
		}
	}
	return f, nil
}

// wireTag is one top-level field occurrence found by scanning a protobuf
// stream, used to localise where a re-encode diverges from the capture.
type wireTag struct {
	off   int
	field uint64
	wire  uint64
	end   int
}

// scanWireTags walks a protobuf stream record-by-record. It stops (without
// error) at the first byte it cannot consume; the caller uses whatever prefix
// it did walk.
func scanWireTags(b []byte) []wireTag {
	var tags []wireTag
	i := 0
	for i < len(b) {
		start := i
		tag, n := uvarint(b[i:])
		if n == 0 || tag>>3 == 0 {
			return tags
		}
		i += n
		field, wire := tag>>3, tag&7
		t := wireTag{off: start, field: field, wire: wire}
		switch wire {
		case 0:
			_, n := uvarint(b[i:])
			if n == 0 {
				return tags
			}
			i += n
		case 1:
			if i+8 > len(b) {
				return tags
			}
			i += 8
		case 2:
			ln, n := uvarint(b[i:])
			if n == 0 || ln > uint64(len(b)-i-n) {
				return tags
			}
			i += n + int(ln)
		case 3: // group opener: DS2 still uses these (RequestNotifyKillEnemy)
			end, ok := groupEnd(b, i, field)
			if !ok {
				return tags
			}
			i = end
			_, n := uvarint(b[i:])
			if n == 0 {
				return tags
			}
			i += n
		case 4: // stray end-group: treat as end of the parseable stream
			return tags
		default:
			return tags
		}
		t.end = i
		tags = append(tags, t)
	}
	return tags
}

// describeRoundtripDiff explains, in one line, where and why a payload's
// re-encode differs from the capture.
func describeRoundtripDiff(orig, reenc []byte, md protoreflect.MessageDescriptor, unknown []byte) string {
	origTags, newTags := scanWireTags(orig), scanWireTags(reenc)

	var msg string
	n := min(len(origTags), len(newTags))
	for i := 0; i < n; i++ {
		o, w := origTags[i], newTags[i]
		switch {
		case o.field != w.field || o.wire != w.wire:
			msg = fmt.Sprintf("first divergence at byte %d: capture has field %d wire %d, re-encode has field %d wire %d",
				o.off, o.field, o.wire, w.field, w.wire)
		case o.end != w.end:
			msg = fmt.Sprintf("field %d wire %d ends at different offsets (capture %d, re-encode %d): value encoding differs",
				o.field, o.wire, o.end, w.end)
		}
		if msg != "" {
			break
		}
	}
	if msg == "" {
		if len(origTags) != len(newTags) {
			msg = fmt.Sprintf("same prefix, different field count: capture %d top-level fields, re-encode %d",
				len(origTags), len(newTags))
		} else {
			msg = fmt.Sprintf("identical structure, bytes differ (first at %d)", firstDiffOffset(orig, reenc))
		}
	}

	// Fields the capture carries that the schema does not declare. These are
	// the usual culprit: the payload round-trips only because unknown fields
	// are preserved verbatim, and any of them may be a field the schema is
	// missing.
	declared := make(map[uint64]bool)
	for i := 0; i < md.Fields().Len(); i++ {
		declared[uint64(md.Fields().Get(i).Number())] = true
	}
	var extra []uint64
	seen := make(map[uint64]bool)
	for _, t := range origTags {
		if !declared[t.field] && !seen[t.field] {
			seen[t.field] = true
			extra = append(extra, t.field)
		}
	}

	var parts []string
	parts = append(parts, msg)
	if len(extra) > 0 {
		parts = append(parts, fmt.Sprintf("fields in capture but not in schema: %v", extra))
	}
	if len(unknown) > 0 {
		parts = append(parts, fmt.Sprintf("%d unknown bytes retained", len(unknown)))
	}
	return strings.Join(parts, "; ")
}

func firstDiffOffset(a, b []byte) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func printCheckReport(r checkReport, dupes []string, maxFail int) {
	w := os.Stdout
	fmt.Fprintf(w, "corpuscheck: %s\n\n", r.Dir)
	if len(dupes) > 0 {
		fmt.Fprintf(w, "note: schema message names declared in more than one proto file (first wins): %s\n\n",
			strings.Join(dupes, ", "))
	}
	fmt.Fprintf(w, "%-46s %7s %6s %6s %7s %7s %7s %6s %6s %5s\n",
		"bucket", "schema?", "files", "pass", "dec-fail", "rt-fail", "unk-fail", "empty", "nosch", "warn")
	for _, b := range r.Buckets {
		sch := "-"
		if b.Schema != "" {
			sch = "yes"
		} else if b.Whitelist > 0 {
			sch = "empty"
		}
		fmt.Fprintf(w, "%-46s %7s %6d %6d %7d %7d %7d %6d %6d %5d\n",
			b.Name, sch, b.Files, b.Pass, b.FailDecode, b.FailRT, b.FailUnknown, b.SkipEmpty, b.SkipNoSche+b.Whitelist, b.WarnHeader)
	}
	t := r.Totals
	fmt.Fprintf(w, "\n%-46s %7s %6d %6d %7d %7d %7d %6d %6d %5d\n",
		"TOTAL", "", t.Files, t.Pass, t.FailDecode, t.FailRoundtrip, t.FailUnknown, t.SkipEmpty, t.SkipNoSchema+t.Whitelist, t.WarnHeader)

	var fails []fileResult
	for _, b := range r.Buckets {
		fails = append(fails, b.Failures...)
	}
	if len(fails) == 0 {
		fmt.Fprintf(w, "\nno failures\n")
		return
	}
	fmt.Fprintf(w, "\nfailing files (%d total, showing up to %d):\n", len(fails), maxFail)
	for i, f := range fails {
		if i >= maxFail {
			fmt.Fprintf(w, "  ... and %d more (raise -maxfail, or use -json)\n", len(fails)-maxFail)
			break
		}
		fmt.Fprintf(w, "  %s: %s — %s\n", f.File, f.Status, f.Detail)
	}
}
