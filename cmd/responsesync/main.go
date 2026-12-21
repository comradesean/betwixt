// Command responsesync validates the server-response half of the message
// corpus: the s2c messages the corpus files under 0x0000_unknown, whose
// 28-byte header carries no opcode.
//
// # Correlation
//
// A response header is size(4) + opcode=0(4) + index(4) + 16 unexplained
// bytes, and the only thing in it that says what a response answers is the
// message-layer Index at full[8:12] (little-endian), which the server echoes
// from the request it is replying to (rudp.MessageConn.SendReply).
// `dsotool corpus` used that at ingest time to annotate every response file
// with a `replies-to:` line. This tool re-derives the same pairing from the
// corpus itself, independently of that annotation, and checks the annotation
// against the re-derivation:
//
//  1. Every c2s file anywhere in the corpus is a request; every s2c file
//     under 0x0000_unknown is a response. Within a session, files are ordered
//     by their sequence number — the ingest completion order — and walked in
//     that order.
//  2. Each response is paired with the most recent preceding request carrying
//     the same Index. "Most recent preceding" is the rule that survives Index
//     reuse after the counter wraps; the ingest tool uses the same rule, so
//     agreement between the two pairings is expected, and disagreement is a
//     finding about one of them.
//  3. The paired request's opcode (from its bucket or file header) must equal
//     the response's `replies-to:` opcode.
//  4. response.time - request.time is the server's answer latency. A wrong
//     pairing shows up as time running backwards, so negative latencies are
//     counted separately and reported.
//
// # Validation
//
// The request's schema message name (from the corpus bucket names, which are
// the ground truth for opcode-to-message) plus "Response" names the message
// the payload should parse as; descriptors come from the three generated
// schema packages. Every payload is then checked against that descriptor,
// recursively:
//
//   - structural parse: a raw wire walk plus a google.golang.org/protobuf
//     unmarshal cross-check;
//   - fields on the wire the schema does not declare (schema gaps);
//   - wire types that disagree with the schema's field kinds;
//   - proto2 required fields missing from a non-empty payload;
//   - proto2 required fields in schemas whose responses arrived empty — the
//     server and the schema disagree about what "no answer" means. Caveat:
//     these protos were reconstructed from RTTI, and "required" may be a
//     reconstruction artifact rather than an enforced rule;
//   - enum values the schema's enum does not enumerate;
//   - per-field coverage: which schema fields the wire actually uses, and
//     which schema fields never appear.
//
// Payloads whose request opcode has no *Response schema message at all are
// reported as such, with the field numbers seen on the wire — the evidence a
// new schema message would need.
//
// # Usage
//
//	responsesync [-dir corpus] [-only 0x0397,0x03ae] [-session SUBSTR]
//	             [-json] [-maxfind N] [-strict] [-v]
//
// Exits 1 when any payload fails to parse as its mapped schema message, or
// (with -strict) when any finding was reported at all. See README.md in this
// directory for the output format and what this does NOT cover.
package main

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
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

// pushIndex is the message Index every push carries instead of a real one
// (corpus.go); a response never has it, but guard anyway.
const pushIndex uint32 = 0xFFFFFFFF

// maxWalkDepth caps recursion into nested message fields. Payloads nest a
// handful of levels deep; the cap exists so a malformed or exotic payload
// cannot drive the walker into an unbounded descent.
const maxWalkDepth = 8

// capMsg is one parsed corpus file: the header fields plus the raw payload
// from the hex section.
type capMsg struct {
	path      string
	session   string
	dir       string // c2s or s2c
	seq       int    // sequence number from the filename = ingest completion order
	opcode    uint32
	opName    string
	hasOp     bool
	bytesHdr  int
	hasBytes  bool
	index     uint32
	hasIndex  bool
	repliesTo uint32
	repName   string
	hasRep    bool
	clean     bool // false when the header carries the NO CLEAN PARSE note
	ts        float64
	hasTS     bool
	payload   []byte
}

// reqRec is the state kept per message Index while walking a session: the
// most recent request carrying that Index.
type reqRec struct {
	opcode uint32
	ts     float64
	hasTS  bool
	file   string
}

// walkEvent is one observation made while walking a payload against a schema.
// Categories: field (known, wire-compatible), unknown-field, wire-mismatch,
// required-missing, enum-unlisted, depth-limit, stray-end-group, malformed.
type walkEvent struct {
	cat    string
	path   string // "" = top level, "2", "2.3", ...
	num    uint64
	wire   uint64
	detail string
	sample string
	value  uint64
}

// uvarint decodes a protobuf varint. Returns (0, 0) on failure; a genuine
// zero value returns (0, 1), so n == 0 is the only failure signal. Copied
// from cmd/dsotool/corpus.go — that helper lives in a different package main
// and cannot be imported.
func uvarint(b []byte) (uint64, int) {
	var v uint64
	var s uint
	for i, c := range b {
		if i > 9 {
			return 0, 0
		}
		v |= uint64(c&0x7f) << s
		if c&0x80 == 0 {
			return v, i + 1
		}
		s += 7
	}
	return 0, 0
}

// groupEnd finds the offset of the END_GROUP tag matching a group opened at
// start, honouring nesting. Copied from cmd/dsotool/corpus.go.
func groupEnd(b []byte, start int, field uint64) (int, bool) {
	i, depth := start, 1
	for i < len(b) {
		tag, n := uvarint(b[i:])
		if n == 0 {
			return 0, false
		}
		f, wire := tag>>3, tag&7
		if wire == 4 {
			depth--
			if depth == 0 {
				if f != field {
					return 0, false
				}
				return i, true
			}
			i += n
			continue
		}
		i += n
		switch wire {
		case 0:
			_, n := uvarint(b[i:])
			if n == 0 {
				return 0, false
			}
			i += n
		case 1:
			if i+8 > len(b) {
				return 0, false
			}
			i += 8
		case 5:
			if i+4 > len(b) {
				return 0, false
			}
			i += 4
		case 2:
			ln, n := uvarint(b[i:])
			if n == 0 || ln > uint64(len(b)-i-n) {
				return 0, false
			}
			i += n + int(ln)
		case 3:
			depth++
		default:
			return 0, false
		}
		if i > len(b) {
			return 0, false
		}
	}
	return 0, false
}

// parseCorpusMsg reads one corpus file written by `dsotool corpus`: header
// lines of "key: value", then a "hex:" section holding the payload (one hex
// line, possibly empty), then a "protobuf:" structural dump that this tool
// ignores.
func parseCorpusMsg(path string) (*capMsg, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := &capMsg{path: path, seq: -1}
	inHex := false
	var hexLines []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "protobuf:" {
			break
		}
		if line == "hex:" {
			inHex = true
			continue
		}
		if inHex {
			t := strings.TrimSpace(line)
			if t == "" {
				continue
			}
			hexLines = append(hexLines, t)
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch key {
		case "session":
			m.session = val
		case "direction":
			m.dir = val
		case "opcode":
			if op, name, ok2 := parseOpcodeLine(val); ok2 {
				m.opcode, m.opName, m.hasOp = op, name, true
			}
		case "bytes":
			if n, err := strconv.Atoi(val); err == nil {
				m.bytesHdr, m.hasBytes = n, true
			}
		case "proto-off":
			m.clean = !strings.Contains(val, "NO CLEAN PARSE")
		case "index":
			if n, err := strconv.ParseUint(val, 10, 32); err == nil {
				m.index, m.hasIndex = uint32(n), true
			}
		case "replies-to":
			if op, name, ok2 := parseOpcodeLine(val); ok2 {
				m.repliesTo, m.repName, m.hasRep = op, name, true
			}
		case "time":
			if _, r, _ := strings.Cut(val, "("); r != "" {
				if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimRight(r, ")")), 64); err == nil {
					m.ts, m.hasTS = f, true
				}
			}
		case "assembled":
			// informational; ignore
		}
	}
	if m.dir == "" {
		return nil, fmt.Errorf("%s: no direction line", path)
	}
	for _, h := range hexLines {
		b, err := hex.DecodeString(h)
		if err != nil {
			return nil, fmt.Errorf("%s: bad hex section: %w", path, err)
		}
		m.payload = append(m.payload, b...)
	}
	// Sequence number: filename is {session}_{dir}_{i:04d}.txt where i is the
	// global ingest completion order, shared by c2s and s2c.
	base := strings.TrimSuffix(filepath.Base(path), ".txt")
	if idx := strings.LastIndex(base, "_"); idx >= 0 && idx+1 < len(base) {
		if n, err := strconv.Atoi(base[idx+1:]); err == nil {
			m.seq = n
		}
	}
	if m.seq < 0 {
		return nil, fmt.Errorf("%s: cannot parse sequence number from filename", path)
	}
	return m, nil
}

// parseOpcodeLine parses the "0x0397  RequestGetSignList" form used by the
// opcode and replies-to header lines.
func parseOpcodeLine(val string) (uint32, string, bool) {
	f := strings.Fields(val)
	if len(f) == 0 {
		return 0, "", false
	}
	op, err := strconv.ParseUint(f[0], 0, 32)
	if err != nil {
		return 0, "", false
	}
	name := ""
	if len(f) > 1 {
		name = strings.Join(f[1:], " ")
	}
	return uint32(op), name, true
}

// schemaLookup builds the name-to-descriptor map from the three generated
// schema packages, plus the list of every *Response message declared in
// them (for the never-observed coverage report). Top-level and nested
// messages are both registered by short and full name; first registration
// wins, duplicates are recorded. Same approach as cmd/dsotool/corpuscheck.go.
func schemaLookup() (map[string]protoreflect.MessageDescriptor, []protoreflect.MessageDescriptor, []string) {
	files := []protoreflect.FileDescriptor{
		ds2pb.File_DS2_Frpg2RequestMessage_proto,
		sharedpb.File_Shared_Frpg2RequestMessage_proto,
		ds2datapb.File_DS2_Frpg2PlayerData_proto,
	}
	m := map[string]protoreflect.MessageDescriptor{}
	var dupes []string
	var responses []protoreflect.MessageDescriptor
	seenResp := map[string]bool{}
	var add func(list protoreflect.MessageDescriptors)
	add = func(list protoreflect.MessageDescriptors) {
		for i := 0; i < list.Len(); i++ {
			md := list.Get(i)
			for _, k := range []string{string(md.Name()), string(md.FullName())} {
				if _, ok := m[k]; ok {
					if k == string(md.Name()) {
						dupes = append(dupes, k)
					}
					continue
				}
				m[k] = md
			}
			if strings.HasSuffix(string(md.Name()), "Response") && !seenResp[string(md.Name())] {
				seenResp[string(md.Name())] = true
				responses = append(responses, md)
			}
			add(md.Messages())
		}
	}
	for _, f := range files {
		add(f.Messages())
	}
	return m, responses, dupes
}

// wireOK reports whether wire type w is the one the schema expects for fd.
func wireOK(fd protoreflect.FieldDescriptor, w uint64) bool {
	switch fd.Kind() {
	case protoreflect.DoubleKind, protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind:
		return w == 1
	case protoreflect.FloatKind, protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind:
		return w == 5
	case protoreflect.StringKind, protoreflect.BytesKind, protoreflect.MessageKind:
		return w == 2
	case protoreflect.GroupKind:
		return w == 3
	default: // varint kinds: int*, uint*, bool, enum, sint*
		return w == 0
	}
}

func childPath(path string, num uint64) string {
	n := strconv.FormatUint(num, 10)
	if path == "" {
		return n
	}
	return path + "." + n
}

func hexCap(b []byte) string {
	if len(b) > 16 {
		b = b[:16]
	}
	return hex.EncodeToString(b)
}

// walkPayload walks a raw protobuf payload against md and records every
// observation as a walkEvent. md may be nil (no schema): then every field is
// reported as an unknown-field, message fields are not recursed into, and
// required checks are skipped — the walk still validates the stream is
// structurally well-formed and consumes exactly to the end.
func walkPayload(b []byte, md protoreflect.MessageDescriptor, path string, depth int, evs *[]walkEvent) {
	if depth > maxWalkDepth {
		*evs = append(*evs, walkEvent{cat: "depth-limit", path: path})
		return
	}
	seen := map[uint64]bool{}
	emit := func(e walkEvent) {
		e.path = path
		*evs = append(*evs, e)
	}
	i := 0
	for i < len(b) {
		start := i
		tag, n := uvarint(b[i:])
		if n == 0 || tag>>3 == 0 {
			emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("bad tag at byte %d", i)})
			return
		}
		i += n
		num, wire := tag>>3, tag&7
		var fd protoreflect.FieldDescriptor
		known := false
		if md != nil {
			fd = md.Fields().ByNumber(protoreflect.FieldNumber(num))
			known = fd != nil
		}

		switch wire {
		case 0: // varint
			v, n := uvarint(b[i:])
			if n == 0 {
				emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("truncated varint field %d at byte %d", num, i)})
				return
			}
			i += n
			if !known {
				emit(walkEvent{cat: "unknown-field", num: num, wire: wire, sample: hexCap(b[start:i])})
			} else if !wireOK(fd, wire) {
				emit(walkEvent{cat: "wire-mismatch", num: num, wire: wire, detail: fd.Kind().String()})
			} else {
				seen[num] = true
				emit(walkEvent{cat: "field", num: num, wire: wire})
				if fd.Kind() == protoreflect.EnumKind {
					if fd.Enum().Values().ByNumber(protoreflect.EnumNumber(v)) == nil {
						emit(walkEvent{cat: "enum-unlisted", num: num, value: v, detail: string(fd.Name())})
					}
				}
			}
		case 1: // 64-bit
			if i+8 > len(b) {
				emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("truncated 64-bit field %d at byte %d", num, i)})
				return
			}
			i += 8
			walkFixed(emit, &seen, known, fd, num, wire, b[start:i])
		case 5: // 32-bit
			if i+4 > len(b) {
				emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("truncated 32-bit field %d at byte %d", num, i)})
				return
			}
			i += 4
			walkFixed(emit, &seen, known, fd, num, wire, b[start:i])
		default:
			walkDelimitedAndGroups(b, &i, start, num, wire, md, known, fd, path, depth, seen, emit, evs)
		}
	}
	if md != nil {
		fl := md.Fields()
		for j := 0; j < fl.Len(); j++ {
			f := fl.Get(j)
			if f.Cardinality() == protoreflect.Required && !seen[uint64(f.Number())] {
				emit(walkEvent{cat: "required-missing", num: uint64(f.Number()), detail: string(f.Name())})
			}
		}
	}
}

// walkFixed handles wire types 1 and 5, which carry no length and need no
// recursion.
func walkFixed(emit func(walkEvent), seen *map[uint64]bool, known bool, fd protoreflect.FieldDescriptor, num, wire uint64, raw []byte) {
	if !known {
		emit(walkEvent{cat: "unknown-field", num: num, wire: wire, sample: hexCap(raw)})
	} else if !wireOK(fd, wire) {
		emit(walkEvent{cat: "wire-mismatch", num: num, wire: wire, detail: fd.Kind().String()})
	} else {
		(*seen)[num] = true
		emit(walkEvent{cat: "field", num: num, wire: wire})
	}
}

// walkDelimitedAndGroups handles wire types 2 (length-delimited: string,
// bytes, embedded message), 3 (start group), 4 (stray end group) and the
// invalid 6/7.
func walkDelimitedAndGroups(b []byte, i *int, start int, num, wire uint64, md protoreflect.MessageDescriptor, known bool, fd protoreflect.FieldDescriptor, path string, depth int, seen map[uint64]bool, emit func(walkEvent), evs *[]walkEvent) {
	switch wire {
	case 2:
		ln, n := uvarint(b[*i:])
		if n == 0 || ln > uint64(len(b)-*i-n) {
			emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("truncated length-delimited field %d at byte %d", num, *i)})
			*i = len(b)
			return
		}
		*i += n
		val := b[*i : *i+int(ln)]
		*i += int(ln)
		if !known {
			emit(walkEvent{cat: "unknown-field", num: num, wire: wire, sample: hexCap(val)})
			return
		}
		switch fd.Kind() {
		case protoreflect.MessageKind:
			seen[num] = true
			emit(walkEvent{cat: "field", num: num, wire: wire})
			walkPayload(val, fd.Message(), childPath(path, num), depth+1, evs)
		case protoreflect.GroupKind:
			// Schema says group, wire says length-delimited: a mismatch,
			// but the bytes are self-delimited, so recurse anyway.
			emit(walkEvent{cat: "wire-mismatch", num: num, wire: wire, detail: "group on wire 2"})
			walkPayload(val, fd.Message(), childPath(path, num), depth+1, evs)
		default:
			if !wireOK(fd, wire) {
				emit(walkEvent{cat: "wire-mismatch", num: num, wire: wire, detail: fd.Kind().String()})
				return
			}
			seen[num] = true
			emit(walkEvent{cat: "field", num: num, wire: wire})
			// string/bytes values are opaque to this tool: no content
			// checks (see README, limitations).
		}
	case 3: // start group
		end, ok := groupEnd(b, *i, num)
		if !ok {
			emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("unterminated group field %d at byte %d", num, start)})
			*i = len(b)
			return
		}
		if !known {
			emit(walkEvent{cat: "unknown-field", num: num, wire: wire, detail: "group", sample: hexCap(b[*i:end])})
		} else if fd.Kind() != protoreflect.GroupKind {
			emit(walkEvent{cat: "wire-mismatch", num: num, wire: wire, detail: "schema kind " + fd.Kind().String() + ", wire is start-group"})
		} else {
			seen[num] = true
			emit(walkEvent{cat: "field", num: num, wire: wire})
		}
		if known && fd.Kind() == protoreflect.GroupKind {
			walkPayload(b[*i:end], fd.Message(), childPath(path, num), depth+1, evs)
		}
		*i = end
		if _, n := uvarint(b[*i:]); n > 0 {
			*i += n
		} else {
			emit(walkEvent{cat: "malformed", detail: fmt.Sprintf("bad end-group tag field %d at byte %d", num, *i)})
			*i = len(b)
		}
	case 4: // stray end group
		emit(walkEvent{cat: "stray-end-group", num: num})
		*i = len(b)
	default: // 6, 7
		emit(walkEvent{cat: "malformed", num: num, wire: wire, detail: fmt.Sprintf("invalid wire type at byte %d", start)})
		*i = len(b)
	}
}

// fstat counts observations of one field at one path.
type fstat struct {
	occ  int            // occurrences (a repeated field seen 3x in one response counts 3)
	msgs int            // responses in which it appeared at least once
	wire map[uint64]int // wire types seen, by type
}

// finding is one aggregated class of problem: all responses that produced
// the same (category, path, field, detail) collapse into one entry, with a
// count and an example.
type finding struct {
	cat     string
	path    string
	num     uint64
	detail  string
	sample  string
	count   int
	example string
}

// typeAgg aggregates everything observed for one request opcode.
type typeAgg struct {
	opcode     uint32
	reqName    string
	respName   string
	schemaMD   protoreflect.MessageDescriptor
	schemaFull string
	total      int
	empty      int
	payload    int
	noSchema   int // payload present, no schema to validate against
	parseOK    int
	parseFail  int
	paired     int
	unpaired   int
	disagree   int
	dupIdx     int
	unmapped   int // no replies-to line at all
	negLat     int
	latencies  []float64
	respIdx    map[uint32]bool
	fields     map[string]map[uint64]*fstat
	findings   map[string]*finding
	seen       map[string]map[uint64]bool // per-response dedup for msgs counts
}

func newTypeAgg(opcode uint32, reqName string) *typeAgg {
	return &typeAgg{
		opcode:   opcode,
		reqName:  reqName,
		respIdx:  map[uint32]bool{},
		fields:   map[string]map[uint64]*fstat{},
		findings: map[string]*finding{},
	}
}

func (a *typeAgg) addFinding(cat, path string, num uint64, detail, sample, file string) {
	key := cat + "|" + path + "|" + strconv.FormatUint(num, 10) + "|" + detail
	f, ok := a.findings[key]
	if !ok {
		f = &finding{cat: cat, path: path, num: num, detail: detail, sample: sample, example: file}
		a.findings[key] = f
	}
	f.count++
}

// addEvents folds one response's walk events into the aggregates. a.seen is
// reset per response so that a field's msgs count deduplicates within a
// response while occ counts every occurrence.
func (a *typeAgg) addEvents(evs []walkEvent, file string) {
	for _, e := range evs {
		switch e.cat {
		case "field":
			byNum, ok := a.fields[e.path]
			if !ok {
				byNum = map[uint64]*fstat{}
				a.fields[e.path] = byNum
			}
			st, ok := byNum[e.num]
			if !ok {
				st = &fstat{wire: map[uint64]int{}}
				byNum[e.num] = st
			}
			st.occ++
			st.wire[e.wire]++
			if _, ok := a.seen[e.path][e.num]; !ok {
				if _, ok2 := a.seen[e.path]; !ok2 {
					a.seen[e.path] = map[uint64]bool{}
				}
				a.seen[e.path][e.num] = true
				st.msgs++
			}
		case "unknown-field":
			a.addFinding("unknown-field", e.path, e.num, e.detail, e.sample, file)
		case "wire-mismatch", "required-missing", "enum-unlisted", "depth-limit", "stray-end-group", "malformed":
			a.addFinding(e.cat, e.path, e.num, e.detail, e.sample, file)
		}
	}
}

// requiredNamesOf lists the required field names of md, in declaration order.
func requiredNamesOf(md protoreflect.MessageDescriptor) []string {
	var out []string
	fl := md.Fields()
	for j := 0; j < fl.Len(); j++ {
		if f := fl.Get(j); f.Cardinality() == protoreflect.Required {
			out = append(out, string(f.Name()))
		}
	}
	return out
}

// validate checks one response payload against the schema its request names,
// and folds everything observed into a. hint is the request name derived from
// index pairing, used when the file carries no replies-to line of its own.
func (a *typeAgg) validate(m *capMsg, opName map[uint32]string, schemas map[string]protoreflect.MessageDescriptor, hint string) {
	if m.hasBytes && m.bytesHdr != len(m.payload) {
		a.addFinding("header-bytes-mismatch", "", 0,
			fmt.Sprintf("header says %d, payload is %d bytes", m.bytesHdr, len(m.payload)), "", m.path)
	}
	if !m.clean {
		a.addFinding("no-clean-parse", "", 0, "ingest flagged this message as not cleanly parsing", "", m.path)
	}

	reqName := ""
	if m.hasRep {
		if n, ok := opName[m.repliesTo]; ok {
			reqName = n
		} else {
			reqName = m.repName
		}
	} else {
		a.unmapped++
		a.addFinding("no-replies-to", "", 0, "response has no replies-to line", "", m.path)
		reqName = hint
	}
	a.respName = reqName + "Response"
	a.schemaMD = schemas[a.respName]
	if a.schemaMD != nil {
		a.schemaFull = string(a.schemaMD.FullName())
	}

	if len(m.payload) == 0 {
		a.empty++
		if a.schemaMD == nil {
			return
		}
		if a.schemaMD.Fields().Len() == 0 {
			return // empty placeholder schema, consistent with an empty reply
		}
		if req := requiredNamesOf(a.schemaMD); len(req) > 0 {
			a.addFinding("empty-omits-required", "", 0,
				"schema requires "+strings.Join(req, ","), "", m.path)
		}
		return
	}

	a.payload++
	var evs []walkEvent
	if a.schemaMD == nil {
		a.noSchema++
		// No schema: walk anyway so the stream is structurally validated
		// and the field numbers seen are recorded as unknown-field findings
		// — the evidence a new schema message would need.
		walkPayload(m.payload, nil, "", 0, &evs)
		a.addEvents(evs, m.path)
		return
	}

	dyn := dynamicpb.NewMessage(a.schemaMD)
	if err := proto.Unmarshal(m.payload, dyn); err != nil {
		a.parseFail++
		a.addFinding("parse-error", "", 0, err.Error(), hexCap(m.payload), m.path)
	} else {
		a.parseOK++
	}
	walkPayload(m.payload, a.schemaMD, "", 0, &evs)
	a.addEvents(evs, m.path)
}

func main() {
	dir := flag.String("dir", "corpus", "corpus directory to scan")
	only := flag.String("only", "", "comma-separated opcodes (0xNNNN) to feature in the report; everything is still validated")
	session := flag.String("session", "", "only scan sessions whose name contains this substring")
	asJSON := flag.Bool("json", false, "emit the full report as JSON")
	maxFind := flag.Int("maxfind", 20, "max finding kinds to list per type in text mode (JSON is never truncated)")
	strict := flag.Bool("strict", false, "exit 1 if any finding was reported, not just parse failures")
	verbose := flag.Bool("v", false, "log per-file statuses to stderr")
	flag.Parse()

	// The -maxfind cap is a text-report device: JSON output promises the
	// full finding list (flag help, README), so lift the cap there.
	findCap := *maxFind
	if *asJSON {
		findCap = 0
	}

	onlyOps := map[uint32]bool{}
	for _, s := range strings.Split(*only, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		// Require the 0x prefix: ParseUint base 0 would read "0397" as octal.
		if !strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X") {
			fmt.Fprintf(os.Stderr, "responsesync: -only values must be hex with a 0x prefix, got %q\n", s)
			os.Exit(2)
		}
		n, err := strconv.ParseUint(s, 0, 32)
		if err != nil {
			fmt.Fprintf(os.Stderr, "responsesync: bad -only value %q: %v\n", s, err)
			os.Exit(2)
		}
		onlyOps[uint32(n)] = true
	}

	schemas, allResponses, schemaDupes := schemaLookup()
	opName := map[uint32]string{}

	// Scan buckets. Bucket directory names are the ground truth for
	// opcode-to-message: {0xNNNN}_{MessageName}, PUSH_ prefix for push
	// buckets, 0x0000_unknown for the response bucket.
	buckets, err := os.ReadDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "responsesync: %v\n", err)
		os.Exit(1)
	}
	var requests, responses []*capMsg
	scanAnomalies := 0
	for _, be := range buckets {
		if !be.IsDir() {
			continue
		}
		bname := be.Name()
		op, msgName, isPush := parseBucketDir(bname)
		if isPush {
			continue // push payloads live under a wrapper opcode; out of scope
		}
		if op != 0 && msgName != "" {
			if _, ok := opName[op]; !ok {
				opName[op] = msgName
			}
		}
		isUnknownBucket := op == 0 && msgName == ""
		fentries, err := os.ReadDir(filepath.Join(*dir, bname))
		if err != nil {
			fmt.Fprintf(os.Stderr, "responsesync: %v\n", err)
			os.Exit(1)
		}
		for _, fe := range fentries {
			if fe.IsDir() || !strings.HasSuffix(fe.Name(), ".txt") {
				continue
			}
			m, err := parseCorpusMsg(filepath.Join(*dir, bname, fe.Name()))
			if err != nil {
				fmt.Fprintf(os.Stderr, "responsesync: skip %s: %v\n", fe.Name(), err)
				scanAnomalies++
				continue
			}
			// Bucket-name name wins; c2s file headers fill gaps.
			if m.dir == "c2s" && m.hasOp && m.opName != "" {
				if _, ok := opName[m.opcode]; !ok {
					opName[m.opcode] = m.opName
				}
			}
			switch {
			case m.dir == "c2s":
				requests = append(requests, m)
			case m.dir == "s2c" && isUnknownBucket:
				responses = append(responses, m)
			default:
				scanAnomalies++
			}
		}
	}

	// Group by session and walk each session in sequence order.
	groups := map[string][]*capMsg{}
	all := make([]*capMsg, 0, len(requests)+len(responses))
	all = append(all, requests...)
	all = append(all, responses...)
	// Count from the filtered set, not from the corpus-wide requests/responses
	// slices: with -session the report's responses/requests/paired numbers all
	// have to describe the filtered scope, or the pairing denominator
	// (paired/responses) mixes two scopes.
	var nReq, nResp int
	for _, m := range all {
		if *session != "" && !strings.Contains(m.session, *session) {
			continue
		}
		if m.dir == "c2s" {
			nReq++
		} else {
			nResp++
		}
		groups[m.session] = append(groups[m.session], m)
	}
	sessionNames := make([]string, 0, len(groups))
	for s := range groups {
		sessionNames = append(sessionNames, s)
	}
	sort.Strings(sessionNames)

	aggs := map[uint32]*typeAgg{}
	var nPaired, nUnpaired, nDisagree, nDupIdx, negLatTotal int
	var allLatencies []float64
	getAgg := func(opcode uint32, reqName string) *typeAgg {
		a, ok := aggs[opcode]
		if !ok {
			a = newTypeAgg(opcode, reqName)
			aggs[opcode] = a
		}
		return a
	}

	for _, sname := range sessionNames {
		msgs := groups[sname]
		sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].seq < msgs[j].seq })
		last := map[uint32]*reqRec{}
		for _, m := range msgs {
			if m.dir == "c2s" {
				if m.hasIndex && m.hasOp && m.opcode != 0 && m.index != pushIndex {
					last[m.index] = &reqRec{opcode: m.opcode, ts: m.ts, hasTS: m.hasTS, file: m.path}
				}
				continue
			}
			// s2c response: pair by Index, then validate.
			key := uint32(0)
			if m.hasRep {
				key = m.repliesTo
			}
			var rr *reqRec
			if m.hasIndex && m.index != pushIndex {
				rr = last[m.index]
			}
			if key == 0 && rr != nil {
				key = rr.opcode
			}
			reqName := opName[key]
			if reqName == "" && m.hasRep {
				reqName = m.repName
			}
			a := getAgg(key, reqName)
			a.total++
			if rr != nil {
				a.paired++
				nPaired++
				if m.hasRep && m.repliesTo != rr.opcode {
					a.disagree++
					nDisagree++
					a.addFinding("opcode-disagree", "", 0,
						fmt.Sprintf("header says 0x%04x, pairing says 0x%04x", m.repliesTo, rr.opcode), "", m.path)
				}
				if a.respIdx[m.index] {
					a.dupIdx++
					nDupIdx++
				} else {
					a.respIdx[m.index] = true
				}
				if m.hasTS && rr.hasTS {
					lat := m.ts - rr.ts
					if lat < 0 {
						a.negLat++
						negLatTotal++
					}
					a.latencies = append(a.latencies, lat)
					allLatencies = append(allLatencies, lat)
				}
			} else {
				a.unpaired++
				nUnpaired++
			}
			a.seen = map[string]map[uint64]bool{}
			a.validate(m, opName, schemas, reqName)
			if *verbose {
				fmt.Fprintf(os.Stderr, "%s dir=%s replies-to=0x%04x payload=%d\n",
					m.path, m.dir, m.repliesTo, len(m.payload))
			}
		}
	}

	// Build the report.
	out := &syncOut{
		Dir: *dir, Responses: nResp, Requests: nReq,
		Sessions: len(sessionNames),
		Paired:   nPaired, Unpaired: nUnpaired, OpcodeDisagree: nDisagree,
		DupRequestIndex: nDupIdx, NegativeLatency: negLatTotal,
		ScanAnomalies: scanAnomalies,
	}
	if len(allLatencies) > 0 {
		s := append([]float64(nil), allLatencies...)
		sort.Float64s(s)
		out.Latency = latencyOut{N: len(s), P50: ms(pct(s, 0.5)), P90: ms(pct(s, 0.9)), Max: ms(s[len(s)-1])}
	}
	ops := make([]int, 0, len(aggs))
	for op := range aggs {
		ops = append(ops, int(op))
	}
	sort.Ints(ops)
	for _, op := range ops {
		a := aggs[uint32(op)]
		out.PayloadOK += a.parseOK
		out.PayloadFail += a.parseFail
		out.EmptyResponses += a.empty
		out.Types = append(out.Types, aggToOut(a, findCap))
	}
	observed := map[string]bool{}
	for _, a := range aggs {
		if a.schemaMD != nil && a.respName != "" {
			observed[a.respName] = true
		}
	}
	for _, md := range allResponses {
		if !observed[string(md.Name())] {
			out.UnobservedResponse = append(out.UnobservedResponse, string(md.FullName()))
		}
	}
	sort.Strings(out.UnobservedResponse)
	out.SchemaDupes = schemaDupes

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(os.Stderr, "responsesync: json encode: %v\n", err)
			os.Exit(1)
		}
	} else {
		printText(out, onlyOps)
	}

	totalFindings := 0
	for _, t := range out.Types {
		totalFindings += len(t.Findings)
	}
	if out.PayloadFail > 0 {
		fmt.Fprintf(os.Stderr, "responsesync: %d payloads failed to parse against their mapped schema\n", out.PayloadFail)
		os.Exit(1)
	}
	if *strict && totalFindings > 0 {
		os.Exit(1)
	}
}

// pct returns the p-th percentile (0..1) of a sorted slice.
func pct(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	k := int(math.Ceil(p*float64(len(sorted)))) - 1
	if k < 0 {
		k = 0
	}
	if k >= len(sorted) {
		k = len(sorted) - 1
	}
	return sorted[k]
}

type latencyOut struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50_ms,omitempty"`
	P90 float64 `json:"p90_ms,omitempty"`
	Max float64 `json:"max_ms,omitempty"`
}

type fieldOut struct {
	Num   uint64 `json:"num"`
	Name  string `json:"name,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
	Msgs  int    `json:"msgs"`
	Occ   int    `json:"occ"`
	Wires string `json:"wires,omitempty"`
}

type findingOut struct {
	Category string `json:"category"`
	Path     string `json:"path,omitempty"`
	Field    uint64 `json:"field,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Sample   string `json:"sample,omitempty"`
	Count    int    `json:"count"`
	Example  string `json:"example,omitempty"`
}

type typeOut struct {
	Opcode        string       `json:"opcode"`
	Request       string       `json:"request,omitempty"`
	Response      string       `json:"response,omitempty"`
	Schema        string       `json:"schema"` // matched | empty-placeholder | missing | unmapped
	Total         int          `json:"total"`
	Empty         int          `json:"empty"`
	Payload       int          `json:"payload"`
	ParseOK       int          `json:"parse_ok,omitempty"`
	ParseFail     int          `json:"parse_fail,omitempty"`
	NoSchema      int          `json:"no_schema_payload,omitempty"`
	Paired        int          `json:"paired"`
	Unpaired      int          `json:"unpaired,omitempty"`
	Disagree      int          `json:"opcode_disagree,omitempty"`
	DupIdx        int          `json:"dup_request_index,omitempty"`
	NegLat        int          `json:"negative_latency,omitempty"`
	Latency       latencyOut   `json:"latency,omitempty"`
	Fields        []fieldOut   `json:"fields,omitempty"`
	NeverObserved []string     `json:"never_observed,omitempty"`
	Findings      []findingOut `json:"findings,omitempty"`
	FindingsTrunc int          `json:"findings_truncated,omitempty"`
}

type syncOut struct {
	Dir                string     `json:"dir"`
	Responses          int        `json:"responses"`
	Requests           int        `json:"requests"`
	Sessions           int        `json:"sessions"`
	Paired             int        `json:"paired"`
	Unpaired           int        `json:"unpaired"`
	OpcodeDisagree     int        `json:"opcode_disagree"`
	DupRequestIndex    int        `json:"dup_request_index"`
	NegativeLatency    int        `json:"negative_latency"`
	Latency            latencyOut `json:"latency"`
	PayloadOK          int        `json:"payload_parse_ok"`
	PayloadFail        int        `json:"payload_parse_fail"`
	EmptyResponses     int        `json:"empty_responses"`
	ScanAnomalies      int        `json:"scan_anomalies"`
	Types              []typeOut  `json:"types"`
	UnobservedResponse []string   `json:"unobserved_response_schemas"`
	SchemaDupes        []string   `json:"schema_duplicate_names"`
}

func ms(seconds float64) float64 { return math.Round(seconds*1000*10) / 10 }

func wireList(w map[uint64]int) string {
	if len(w) == 0 {
		return ""
	}
	ks := make([]int, 0, len(w))
	for k := range w {
		ks = append(ks, int(k))
	}
	sort.Ints(ks)
	parts := make([]string, 0, len(ks))
	for _, k := range ks {
		parts = append(parts, fmt.Sprintf("%d:%d", k, w[uint64(k)]))
	}
	return strings.Join(parts, ",")
}

// aggToOut converts one typeAgg into its report form. maxFind caps the
// findings list (0 = no cap); the number omitted is returned.
func aggToOut(a *typeAgg, maxFind int) typeOut {
	to := typeOut{
		Opcode:    fmt.Sprintf("0x%04x", a.opcode),
		Request:   a.reqName,
		Response:  a.respName,
		Schema:    "missing",
		Total:     a.total,
		Empty:     a.empty,
		Payload:   a.payload,
		ParseOK:   a.parseOK,
		ParseFail: a.parseFail,
		NoSchema:  a.noSchema,
		Paired:    a.paired,
		Unpaired:  a.unpaired,
		Disagree:  a.disagree,
		DupIdx:    a.dupIdx,
		NegLat:    a.negLat,
	}
	if a.opcode == 0 {
		to.Schema = "unmapped"
		to.Request = ""
		to.Response = ""
	}
	if a.schemaMD != nil {
		to.Response = string(a.schemaMD.Name())
		if a.schemaMD.Fields().Len() == 0 {
			to.Schema = "empty-placeholder"
		} else {
			to.Schema = "matched"
		}
	}
	if len(a.latencies) > 0 {
		s := append([]float64(nil), a.latencies...)
		sort.Float64s(s)
		to.Latency = latencyOut{N: len(s), P50: ms(pct(s, 0.5)), P90: ms(pct(s, 0.9)), Max: ms(s[len(s)-1])}
	}
	if a.schemaMD != nil {
		fl := a.schemaMD.Fields()
		for j := 0; j < fl.Len(); j++ {
			fd := fl.Get(j)
			num := uint64(fd.Number())
			if st, ok := a.fields[""][num]; ok {
				to.Fields = append(to.Fields, fieldOut{
					Num: num, Name: string(fd.Name()), Kind: fd.Kind().String(),
					Label: fd.Cardinality().String(), Msgs: st.msgs, Occ: st.occ, Wires: wireList(st.wire),
				})
			} else {
				to.NeverObserved = append(to.NeverObserved, string(fd.Name()))
			}
		}
	}

	finds := make([]findingOut, 0, len(a.findings))
	for _, f := range a.findings {
		finds = append(finds, findingOut{
			Category: f.cat, Path: f.path, Field: f.num,
			Detail: f.detail, Sample: f.sample, Count: f.count, Example: f.example,
		})
	}
	sort.Slice(finds, func(i, j int) bool {
		if finds[i].Category != finds[j].Category {
			return finds[i].Category < finds[j].Category
		}
		if finds[i].Path != finds[j].Path {
			return finds[i].Path < finds[j].Path
		}
		return finds[i].Field < finds[j].Field
	})
	if maxFind > 0 && len(finds) > maxFind {
		to.FindingsTrunc = len(finds) - maxFind
		finds = finds[:maxFind]
	}
	to.Findings = finds
	return to
}

func printText(out *syncOut, onlyOps map[uint32]bool) {
	w := os.Stdout
	fmt.Fprintf(w, "responsesync  corpus: %s\n", out.Dir)
	fmt.Fprintf(w, "  responses %d | requests %d | sessions %d\n", out.Responses, out.Requests, out.Sessions)
	fmt.Fprintf(w, "  paired by index %d/%d | opcode disagreements %d | dup reply indices %d | negative latencies %d\n",
		out.Paired, out.Responses, out.OpcodeDisagree, out.DupRequestIndex, out.NegativeLatency)
	if out.Latency.N > 0 {
		fmt.Fprintf(w, "  latency p50 %.1fms p90 %.1fms max %.1fms (n=%d)\n",
			out.Latency.P50, out.Latency.P90, out.Latency.Max, out.Latency.N)
	}
	fmt.Fprintf(w, "  payloads: %d parsed ok, %d parse failures; %d responses empty; %d scan anomalies\n",
		out.PayloadOK, out.PayloadFail, out.EmptyResponses, out.ScanAnomalies)
	if len(out.SchemaDupes) > 0 {
		fmt.Fprintf(w, "  schema duplicate names (first file wins): %s\n", strings.Join(out.SchemaDupes, ", "))
	}

	shown := 0
	for _, t := range out.Types {
		if len(onlyOps) > 0 {
			op, err := strconv.ParseUint(strings.TrimPrefix(t.Opcode, "0x"), 16, 32)
			if err != nil || !onlyOps[uint32(op)] {
				continue
			}
		}
		shown++
		fmt.Fprintf(w, "\n  %s %s -> %s [%s]\n", t.Opcode, t.Request, t.Response, t.Schema)
		fmt.Fprintf(w, "    responses %d: empty %d, payload %d", t.Total, t.Empty, t.Payload)
		if t.NoSchema > 0 {
			fmt.Fprintf(w, " (%d without schema)", t.NoSchema)
		}
		if t.ParseOK+t.ParseFail > 0 {
			fmt.Fprintf(w, " | parse ok %d, fail %d", t.ParseOK, t.ParseFail)
		}
		fmt.Fprintf(w, "\n")
		fmt.Fprintf(w, "    pairing %d/%d", t.Paired, t.Total)
		if t.Unpaired > 0 {
			fmt.Fprintf(w, ", unpaired %d", t.Unpaired)
		}
		if t.Disagree > 0 {
			fmt.Fprintf(w, ", opcode disagreements %d", t.Disagree)
		}
		if t.DupIdx > 0 {
			fmt.Fprintf(w, ", dup indices %d", t.DupIdx)
		}
		if t.Latency.N > 0 {
			fmt.Fprintf(w, " | latency p50 %.1f p90 %.1f max %.1f ms (n=%d)",
				t.Latency.P50, t.Latency.P90, t.Latency.Max, t.Latency.N)
		}
		if t.NegLat > 0 {
			fmt.Fprintf(w, ", NEGATIVE %d", t.NegLat)
		}
		fmt.Fprintf(w, "\n")
		if len(t.Fields) > 0 || len(t.NeverObserved) > 0 {
			fmt.Fprintf(w, "    fields (seen in payload responses):\n")
			for _, f := range t.Fields {
				fmt.Fprintf(w, "      %d %-28s %-9s %-9s %d/%d payloads, %d occ, wires %s\n",
					f.Num, f.Name, f.Kind, f.Label, f.Msgs, t.Payload, f.Occ, f.Wires)
			}
			if len(t.NeverObserved) > 0 {
				fmt.Fprintf(w, "    never observed: %s\n", strings.Join(t.NeverObserved, ", "))
			}
		}
		if len(t.Findings) == 0 {
			fmt.Fprintf(w, "    findings: none\n")
		} else {
			fmt.Fprintf(w, "    findings:\n")
			for _, f := range t.Findings {
				line := fmt.Sprintf("      [%s]", f.Category)
				if f.Path != "" {
					line += fmt.Sprintf(" path=%s", f.Path)
				}
				if f.Field != 0 {
					line += fmt.Sprintf(" field=%d", f.Field)
				}
				if f.Detail != "" {
					line += fmt.Sprintf(" %q", f.Detail)
				}
				line += fmt.Sprintf(" x%d", f.Count)
				if f.Sample != "" {
					line += " sample=" + f.Sample
				}
				line += "  e.g. " + f.Example
				fmt.Fprintln(w, line)
			}
			if t.FindingsTrunc > 0 {
				fmt.Fprintf(w, "      ... %d more finding kinds (use -maxfind 0 or -json)\n", t.FindingsTrunc)
			}
		}
	}
	if len(onlyOps) > 0 {
		fmt.Fprintf(w, "\n  (-only: %d of %d types shown)\n", shown, len(out.Types))
	}
	if len(out.UnobservedResponse) > 0 {
		fmt.Fprintf(w, "\n  response schemas never observed (%d):\n    %s\n",
			len(out.UnobservedResponse), strings.Join(out.UnobservedResponse, ", "))
	}
}

// parseBucketDir parses a corpus bucket directory name into its opcode,
// message name, and whether it is a PUSH_ bucket.
func parseBucketDir(name string) (uint32, string, bool) {
	isPush := strings.HasPrefix(name, "PUSH_")
	rest := strings.TrimPrefix(name, "PUSH_")
	if len(rest) >= 6 && rest[2] == 'x' {
		if op, err := strconv.ParseUint(rest[:6], 0, 32); err == nil {
			msgName := ""
			if len(rest) > 7 && rest[6] == '_' {
				msgName = rest[7:]
				if msgName == "unknown" {
					msgName = ""
				}
			}
			return uint32(op), msgName, isPush
		}
	}
	return 0, "", isPush
}
