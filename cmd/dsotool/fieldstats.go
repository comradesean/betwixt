// fieldstats measures what the placeholder fields actually carry.
//
// It walks a captured-message corpus, decodes every payload against its
// schema message, and records the value distribution of every field whose
// name is a placeholder — unknown_N, field_N, fN — keyed by schema path:
//
//	MatchingParameter.unknown_10: {0: 2533, 1: 152}
//
// This is the instrument behind tasks/unknown-fields.md, made repeatable:
// point it at any corpus produced by `dsotool corpus` and it re-derives the
// distributions, including the nested ones reachable only by decoding the
// AllStatus blob inside 0x03B8 RequestUpdatePlayerStatus (its status field
// is declared bytes; bytesSubmessages is what tells the walker to look
// inside).
//
// Fields tasks/unknown-fields.md already rates IDENTIFIED are skipped by
// default; -show-identified includes them, tagged.
//
// Usage:
//
//	dsotool fieldstats [-dir corpus] [-bucket NAME]... [-direction c2s|s2c]
//	    [-max-distinct N] [-show-identified] [-out FILE]
//
// See docs/fieldstats.md for the output format and how to interpret it.
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// phRe matches the placeholder field names the schemas use: unknown_N and
// field_N throughout, and the single fN (RequestQueryLoginServerInfo.f2) in
// Shared_Frpg2RequestMessage.proto.
var phRe = regexp.MustCompile(`^(unknown_[0-9]+|field_[0-9]+|f[0-9]+)$`)

// identifiedFields are the (message.field) pairs tasks/unknown-fields.md
// already rates IDENTIFIED from the 2026-08-07/08 corpus. The skip list is
// that table's verdict rows; the 628855a commit message says "39 identified"
// but the table it documents carries 24 IDENTIFIED rows, and the table is
// the source of truth. Skipped by default; -show-identified includes them
// with a tag.
var identifiedFields = map[string]bool{
	"PushRequestNotifyRingBell.field_2":     true,
	"PushRequestNotifyRingBell.field_3":     true,
	"PushRequestNotifyRingBell.field_4":     true,
	"RequestNotifyRingBell.field_1":         true,
	"RequestNotifyRingBell.field_2":         true,
	"RequestNotifyDeath.field_3":            true,
	"RequestNotifyDeath.field_8":            true,
	"RequestNotifyJoinGuestPlayer.field_1":  true,
	"RequestNotifyJoinGuestPlayer.field_2":  true,
	"RequestNotifyJoinGuestPlayer.field_6":  true,
	"RequestNotifyJoinGuestPlayer.field_7":  true,
	"RequestNotifyJoinGuestPlayer.field_8":  true,
	"RequestNotifyJoinGuestPlayer.field_9":  true,
	"RequestNotifyLeaveGuestPlayer.field_1": true,
	"RequestNotifyLeaveGuestPlayer.field_2": true,
	"RequestNotifyLeaveGuestPlayer.field_4": true,
	"RequestNotifyJoinSession.field_1":      true,
	"RequestNotifyJoinSession.field_2":      true,
	"RequestNotifyLeaveSession.field_1":     true,
	"RequestNotifyLeaveSession.field_2":     true,
	"MatchingParameter.unknown_10":          true,
	"PlayerLocation.unknown_5":              true,
	"PlayerStatus.unknown_16":               true,
	"StatsInfo.unknown_18":                  true,
}

// bytesSubmessages names the bytes fields that the server code and the
// corpus show to carry a serialized message of another type. Walking them
// recursively is what makes the placeholder fields inside the 0x03B8 status
// blob (~30 of them) measurable; internal/server/game/playerdata.go
// documents the AllStatus layout this is based on. Extend only with
// evidence. Keys are "MessageShortName.fieldName"; values are target message
// short names resolvable through schemaLookup.
var bytesSubmessages = map[string]string{
	"RequestUpdatePlayerStatus.status": "AllStatus",
}

// fieldStat accumulates one placeholder field's measurements across every
// message instance walked.
type fieldStat struct {
	parent   string // containing message short name, e.g. "MatchingParameter"
	field    string // field name, e.g. "unknown_10"
	number   int32  // field number, for stable ordering
	repeated bool

	n        int // parent instances walked (opportunities for the field)
	present  int // parent instances that serialized the field
	elements int // repeated fields: total elements seen

	values   map[string]int // rendered value -> count
	carriers map[string]int // carrier message name -> messages in which present

	isFloat    bool // value kind is float (min/max rendered as float)
	hasNum     bool // at least one numeric value recorded
	minF, maxF float64
}

// record folds one serialized value into the distribution.
func (fs *fieldStat) record(v protoreflect.Value, fd protoreflect.FieldDescriptor) {
	s, numeric, isFloat := renderScalar(v, fd)
	fs.values[s]++
	if !numeric {
		return
	}
	var f float64
	switch fd.Kind() {
	case protoreflect.EnumKind:
		f = float64(v.Enum())
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
		f = float64(v.Uint())
	case protoreflect.Int32Kind, protoreflect.Int64Kind,
		protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		f = float64(v.Int())
	default:
		f = v.Float()
	}
	if !fs.hasNum {
		fs.minF, fs.maxF, fs.hasNum, fs.isFloat = f, f, true, isFloat
		return
	}
	if f < fs.minF {
		fs.minF = f
	}
	if f > fs.maxF {
		fs.maxF = f
	}
}

// minMax renders the observed numeric range.
func (fs *fieldStat) minMax() (string, string) {
	if fs.isFloat {
		return strconv.FormatFloat(fs.minF, 'g', 6, 64),
			strconv.FormatFloat(fs.maxF, 'g', 6, 64)
	}
	return strconv.FormatInt(int64(fs.minF), 10),
		strconv.FormatInt(int64(fs.maxF), 10)
}

// renderScalar turns one wire value into a comparable display string.
// Integers and enums render in decimal; floats keep 6 significant digits;
// strings print quoted when short and printable; bytes show short hex or a
// length placeholder.
func renderScalar(v protoreflect.Value, fd protoreflect.FieldDescriptor) (s string, numeric, isFloat bool) {
	switch fd.Kind() {
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
		return strconv.FormatUint(v.Uint(), 10), true, false
	case protoreflect.Int32Kind, protoreflect.Int64Kind,
		protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		return strconv.FormatInt(v.Int(), 10), true, false
	case protoreflect.EnumKind:
		return strconv.FormatInt(int64(v.Enum()), 10), true, false
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return strconv.FormatFloat(v.Float(), 'g', 6, 64), true, true
	case protoreflect.BoolKind:
		return strconv.FormatBool(v.Bool()), false, false
	case protoreflect.StringKind:
		str := v.String()
		if len(str) <= 24 && isPrintable([]byte(str)) {
			return strconv.Quote(str), false, false
		}
		return fmt.Sprintf("<string:%d>", len(str)), false, false
	case protoreflect.BytesKind:
		b := v.Bytes()
		switch {
		case len(b) == 0:
			return "<empty>", false, false
		case len(b) <= 12:
			return hex.EncodeToString(b), false, false
		default:
			return fmt.Sprintf("<bytes:%d>", len(b)), false, false
		}
	}
	return "<unrenderable>", false, false
}

// walker holds the accumulated stats plus the schema lookups they need.
type walker struct {
	schemas   map[string]protoreflect.MessageDescriptor
	stats     map[string]*fieldStat
	innerFail int // bytes submessages that failed to decode
}

func (w *walker) stat(path, parent, field string, number int32, repeated bool) *fieldStat {
	fs, ok := w.stats[path]
	if !ok {
		fs = &fieldStat{
			parent:   parent,
			field:    field,
			number:   number,
			repeated: repeated,
			values:   map[string]int{},
			carriers: map[string]int{},
		}
		w.stats[path] = fs
	}
	return fs
}

// walk visits one decoded message instance, recording placeholder-field
// values and recursing into submessages. carrier names the bucket the
// message came from, for per-field source attribution.
func (w *walker) walk(md protoreflect.MessageDescriptor, m protoreflect.Message, carrier string) {
	fds := md.Fields()
	parent := string(md.Name())
	for i := 0; i < fds.Len(); i++ {
		fd := fds.Get(i)
		name := string(fd.Name())
		isPH := phRe.MatchString(name)

		var fs *fieldStat
		if isPH {
			path := parent + "." + name
			if fd.IsList() {
				path += "[]"
			}
			fs = w.stat(path, parent, name, int32(fd.Number()), fd.IsList())
			fs.n++ // this parent instance is an opportunity for the field
		}

		if fd.IsList() {
			list := m.Get(fd).List()
			if isPH && list.Len() > 0 {
				fs.present++
				fs.elements += list.Len()
				fs.carriers[carrier]++
				for j := 0; j < list.Len(); j++ {
					fs.record(list.Get(j), fd)
				}
			}
			if fd.Message() != nil {
				for j := 0; j < list.Len(); j++ {
					w.walk(fd.Message(), list.Get(j).Message(), carrier)
				}
			}
			continue
		}

		if fd.Message() != nil {
			if m.Has(fd) {
				w.walk(fd.Message(), m.Get(fd).Message(), carrier)
			}
			continue
		}

		if !m.Has(fd) {
			continue
		}
		if isPH {
			fs.present++
			fs.carriers[carrier]++
			fs.record(m.Get(fd), fd)
		}
		if fd.Kind() == protoreflect.BytesKind {
			if target, ok := bytesSubmessages[parent+"."+name]; ok {
				if tmd, ok := w.schemas[target]; ok {
					sub := dynamicpb.NewMessage(tmd)
					if err := proto.Unmarshal(m.Get(fd).Bytes(), sub); err != nil {
						w.innerFail++
					} else {
						w.walk(tmd, sub, carrier)
					}
				}
			}
		}
	}
}

// valuesLine renders the distribution in the report's key format:
//
//	{0: 2533, 1: 152}
//
// Numeric fields sort by value; anything else sorts by count. Fields with
// more distinct values than maxDistinct collapse to a summary line with the
// numeric range and the most common values.
func (fs *fieldStat) valuesLine(maxDistinct int) string {
	if len(fs.values) == 0 {
		return "(never serialized)"
	}
	type kv struct {
		k string
		v int
	}
	pairs := make([]kv, 0, len(fs.values))
	for k, v := range fs.values {
		pairs = append(pairs, kv{k, v})
	}
	if fs.hasNum {
		sort.Slice(pairs, func(i, j int) bool {
			a, _ := strconv.ParseFloat(pairs[i].k, 64)
			b, _ := strconv.ParseFloat(pairs[j].k, 64)
			if a != b {
				return a < b
			}
			return pairs[i].k < pairs[j].k
		})
	} else {
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].v != pairs[j].v {
				return pairs[i].v > pairs[j].v
			}
			return pairs[i].k < pairs[j].k
		})
	}
	if len(pairs) <= maxDistinct {
		parts := make([]string, len(pairs))
		for i, p := range pairs {
			parts[i] = fmt.Sprintf("%s: %d", p.k, p.v)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	// Collapse: show the range (for numerics) plus the five most common
	// values, re-sorted by count.
	byCount := make([]kv, len(pairs))
	copy(byCount, pairs)
	sort.Slice(byCount, func(i, j int) bool {
		if byCount[i].v != byCount[j].v {
			return byCount[i].v > byCount[j].v
		}
		return byCount[i].k < byCount[j].k
	})
	if len(byCount) > 5 {
		byCount = byCount[:5]
	}
	parts := make([]string, len(byCount))
	for i, p := range byCount {
		parts[i] = fmt.Sprintf("%s: %d", p.k, p.v)
	}
	if fs.hasNum {
		lo, hi := fs.minMax()
		return fmt.Sprintf("{%d distinct values, min %s, max %s, top: %s}",
			len(fs.values), lo, hi, strings.Join(parts, ", "))
	}
	return fmt.Sprintf("{%d distinct values, top: %s}",
		len(fs.values), strings.Join(parts, ", "))
}

// cmdFieldStats implements the fieldstats subcommand.
func cmdFieldStats(args []string) error {
	fs := flag.NewFlagSet("fieldstats", flag.ExitOnError)
	dir := fs.String("dir", "corpus", "corpus root: directory of bucket directories")
	var buckets bucketFilter
	fs.Var(&buckets, "bucket", "only walk buckets whose directory name contains this (repeatable)")
	direction := fs.String("direction", "", "only walk messages whose header direction is this (c2s or s2c); default both")
	maxDistinct := fs.Int("max-distinct", 24, "collapse a field's value list to a summary above this many distinct values")
	showIdentified := fs.Bool("show-identified", false, "include fields already identified in tasks/unknown-fields.md, tagged [identified]")
	outPath := fs.String("out", "", "write the report to this file instead of stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if info, err := os.Stat(*dir); err != nil || !info.IsDir() {
		return fmt.Errorf("fieldstats: %s: not a directory: %w", *dir, err)
	}

	schemas, dupes := schemaLookup()
	if len(dupes) > 0 {
		fmt.Fprintf(os.Stderr, "fieldstats: warning: duplicate message names across schemas: %s\n",
			strings.Join(dupes, ", "))
	}
	w := &walker{schemas: schemas, stats: map[string]*fieldStat{}}

	bucketsAll, err := filepath.Glob(filepath.Join(*dir, "*"))
	if err != nil {
		return err
	}
	var walkedBuckets []string
	noSchemaBuckets := 0
	for _, path := range bucketsAll {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		name := filepath.Base(path)
		if !buckets.match(name) {
			continue
		}
		_, _, msgName, _ := parseBucketDir(name)
		if msgName == "" {
			// No schema mapping (the 0x0000_unknown reply bucket and
			// unreversed pushes); responses are out of scope.
			noSchemaBuckets++
			continue
		}
		md, ok := schemas[msgName]
		if !ok {
			noSchemaBuckets++
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		var files []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			files = append(files, e.Name())
		}
		sort.Strings(files)
		perBucket := 0
		for _, fname := range files {
			cf, err := parseCapFile(filepath.Join(path, fname))
			if err != nil {
				return fmt.Errorf("%s/%s: %w", name, fname, err)
			}
			if *direction != "" && cf.direction != *direction {
				continue
			}
			dyn := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(cf.payload, dyn); err != nil {
				fmt.Fprintf(os.Stderr, "fieldstats: %s/%s: decode failed: %v\n", name, fname, err)
				continue
			}
			w.walk(md, dyn, name)
			perBucket++
		}
		walkedBuckets = append(walkedBuckets, fmt.Sprintf("  %s: %d messages", name, perBucket))
	}

	// Classify every placeholder field the schemas declare.
	type phField struct {
		parent, name string
		repeated     bool
	}
	var declared []phField
	for _, md := range schemas {
		fds := md.Fields()
		for i := 0; i < fds.Len(); i++ {
			fd := fds.Get(i)
			if phRe.MatchString(string(fd.Name())) {
				declared = append(declared, phField{string(md.Name()), string(fd.Name()), fd.IsList()})
			}
		}
	}
	sort.Slice(declared, func(i, j int) bool {
		if declared[i].parent != declared[j].parent {
			return declared[i].parent < declared[j].parent
		}
		return declared[i].name < declared[j].name
	})

	var report strings.Builder
	fmt.Fprintf(&report, "fieldstats: %s\n", *dir)
	fmt.Fprintf(&report, "buckets: %d walked", len(walkedBuckets))
	if noSchemaBuckets > 0 {
		fmt.Fprintf(&report, ", %d skipped (no schema: reply bucket, pushes)", noSchemaBuckets)
	}
	report.WriteString("\n")
	for _, line := range walkedBuckets {
		report.WriteString(line + "\n")
	}

	// Measured vs. identified vs. no-samples.
	var measured, noSamples []string
	totalMeasured, identifiedMeasured := 0, 0
	for path, st := range w.stats {
		if st.n == 0 {
			continue
		}
		totalMeasured++
		if identifiedFields[path] {
			identifiedMeasured++
			if *showIdentified {
				measured = append(measured, path)
			}
			continue
		}
		measured = append(measured, path)
	}
	for _, d := range declared {
		path := d.parent + "." + d.name
		if d.repeated {
			path += "[]"
		}
		if st, ok := w.stats[path]; ok && st.n > 0 {
			continue
		}
		noSamples = append(noSamples, path)
	}
	sort.Strings(measured)
	sort.Strings(noSamples)

	fmt.Fprintf(&report, "\nplaceholder fields: %d declared by the schemas; %d measured in this run",
		len(declared), totalMeasured)
	if identifiedMeasured > 0 {
		fmt.Fprintf(&report, " (%d of them identified in tasks/unknown-fields.md, skipped unless -show-identified)", identifiedMeasured)
	}
	fmt.Fprintf(&report, "; %d with no samples here\n", len(noSamples))

	// Field lines, grouped by parent message then field number.
	entries := make([]*fieldStat, 0, len(measured))
	for _, path := range measured {
		entries = append(entries, w.stats[path])
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.parent != b.parent {
			return a.parent < b.parent
		}
		if a.number != b.number {
			return a.number < b.number
		}
		return a.field < b.field
	})
	report.WriteString("\n")
	for _, st := range entries {
		path := st.parent + "." + st.field
		if st.repeated {
			path += "[]"
		}
		tag := ""
		if identifiedFields[path] {
			tag = "  [identified]"
		}
		fmt.Fprintf(&report, "%s: %s%s\n", path, st.valuesLine(*maxDistinct), tag)
		fmt.Fprintf(&report, "\tn=%d present=%d", st.n, st.present)
		if st.repeated {
			fmt.Fprintf(&report, " elements=%d", st.elements)
		}
		if st.n-st.present > 0 {
			fmt.Fprintf(&report, " absent=%d", st.n-st.present)
		}
		if len(st.carriers) > 0 {
			carriers := make([]string, 0, len(st.carriers))
			for cname, count := range st.carriers {
				op, hasOp, _, _ := parseBucketDir(cname)
				label := cname
				if hasOp {
					label = fmt.Sprintf("%#04x", op)
				}
				carriers = append(carriers, fmt.Sprintf("%s(%d)", label, count))
			}
			sort.Slice(carriers, func(i, j int) bool {
				ci, cj := countOf(carriers[i]), countOf(carriers[j])
				if ci != cj {
					return ci > cj
				}
				return carriers[i] < carriers[j]
			})
			fmt.Fprintf(&report, "\n\tcarriers: %s", strings.Join(carriers, " "))
		}
		report.WriteString("\n")
	}

	if w.innerFail > 0 {
		fmt.Fprintf(&report, "\nwarning: %d bytes submessages failed to decode as their nested type\n", w.innerFail)
	}

	if len(noSamples) > 0 {
		report.WriteString("\n== no samples in this run ==\n")
		report.WriteString("Placeholder fields whose containing message was never walked in this\nrun — their buckets were not selected, or the message type only rides\npayloads this run skipped. Fields that were walked but never serialized\nappear above as (never serialized).\n")
		for _, path := range noSamples {
			tag := ""
			if identifiedFields[path] {
				tag = "  [identified]"
			}
			fmt.Fprintf(&report, "  %s%s\n", path, tag)
		}
	}

	if *outPath != "" {
		if err := os.WriteFile(*outPath, []byte(report.String()), 0o644); err != nil {
			return err
		}
		fmt.Printf("fieldstats: wrote %s (%d bytes)\n", *outPath, report.Len())
		return nil
	}
	fmt.Print(report.String())
	return nil
}

// countOf recovers the message count from a rendered "label(count)" carrier
// entry, for sorting.
func countOf(s string) int {
	open := strings.LastIndexByte(s, '(')
	close := strings.LastIndexByte(s, ')')
	if open < 0 || close < open {
		return 0
	}
	n, _ := strconv.Atoi(s[open+1 : close])
	return n
}
