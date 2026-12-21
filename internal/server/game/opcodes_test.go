package game

import (
	"context"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/server/authtoken"
	"github.com/sstreight/dso/internal/server/store"
)

// The decompilation-derived PS3 map is the blueprint. docs/protocol-map.md is
// PC/SOTFS-derived and lists opcodes this client does not contain, so anything
// built from it — or from the reference checkout, which targets the PC protocol — can end up
// implementing messages that will never arrive and sending pushes that will never
// dispatch.
const ps3MapPath = "../../../docs/protocol-map-ps3.md"

// forbidden are the opcodes docs/protocol-map-ps3.md §"DO NOT IMPLEMENT" calls
// out as present in the PC map but absent from this binary.
//
// SCOPE MATTERS: that map decompiles **v1.00**, and its evidence is sound for
// that build. It is not evidence about v1.10, which adds opcodes v1.00 does not
// have — 0x03FA was on this list until two v1.10 clients were seen sending it,
// and `li r4,0x03fa` really does occur zero times in v1.00 and twice in v1.10.
//
// So an opcode may leave this list on live evidence from a later build. The rest
// stay because nothing has been observed sending them in any version. See
// versions.go.
var forbidden = map[Opcode]string{
	0x03FB: "PushRequestBreakInTarget (PS3 uses 0x03B9-0x03C8)",
	0x03FC: "PushRequestRejectBreakInTarget",
	0x03FD: "PushRequestAllowBreakInTarget",
	0x03FF: "RequestGetAreaBloodMessageList",
	0x0400: "RequestGetAreaBloodstainList",
}

// dispatchedOpcodes is every opcode the registry routes, read from the registry
// itself so the test cannot drift from the dispatcher. It used to be recovered
// by regex-parsing boot.go's source for case labels and resolving them against
// constant declarations across the package — a parser that could only work
// while the dispatcher was a switch. The registry made the parsing unnecessary:
// the table is the table now.
func dispatchedOpcodes(t *testing.T) map[Opcode]route {
	t.Helper()

	// The registry hangs off a Service, so reading it means building one. A
	// bare service is enough: New assembles the registry without touching the
	// store, and these guards only read the registry's keys.
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), authtoken.NewRegistry(), st)

	// A guard that examines nothing passes silently, which is worse than no
	// guard. Both callers depend on this being a real list. The old parser
	// needed a count threshold because it could silently resolve fewer cases;
	// a map cannot lose its own keys, so emptiness is the only drift left.
	if len(svc.routes) == 0 {
		t.Fatal("the opcode registry is empty; these guards are not actually checking anything")
	}
	return svc.routes
}

// TestNoForbiddenOpcodes is the guard that matters most. Implementing any of
// these is silent: the message never arrives, or the push is never dispatched, so
// the feature simply does nothing and looks like a bug elsewhere.
func TestNoForbiddenOpcodes(t *testing.T) {
	for op := range dispatchedOpcodes(t) {
		if why, bad := forbidden[op]; bad {
			t.Errorf("%s is routed but does not exist in BLUS41045 (%s). "+
				"See the DO NOT IMPLEMENT section of docs/protocol-map-ps3.md.",
				op, why)
		}
	}
}

// TestDispatchedOpcodesAreInThePS3Map asserts every routed opcode was actually
// found in the client's own binary, rather than inherited from the PC map or from
// the reference checkout.
func TestDispatchedOpcodesAreInThePS3Map(t *testing.T) {
	doc, err := os.ReadFile(ps3MapPath)
	if err != nil {
		t.Skipf("PS3 map not readable (%v); skipping blueprint check", err)
	}

	// Rows in the confirmed table look like:  | `0x03EC` | R/R | `Request...`
	// Ranges look like:                       | `0x03B9`-`0x03C8` | P x16 | ...
	present := map[Opcode]bool{}
	row := regexp.MustCompile("(?m)^\\| *`(0x[0-9A-Fa-f]{4})`(?:[-–]`(0x[0-9A-Fa-f]{4})`)? *\\|([^|]*)\\|")
	for _, m := range row.FindAllSubmatch(doc, -1) {
		if strings.Contains(string(m[3]), "Absent") {
			continue
		}
		lo, _ := strconv.ParseUint(strings.TrimPrefix(string(m[1]), "0x"), 16, 32)
		hi := lo
		if len(m[2]) > 0 {
			hi, _ = strconv.ParseUint(strings.TrimPrefix(string(m[2]), "0x"), 16, 32)
		}
		for v := lo; v <= hi; v++ {
			present[Opcode(v)] = true
		}
	}
	if len(present) < 50 {
		t.Skipf("only parsed %d opcodes from the map; format has changed, "+
			"fix the parser rather than trusting this test", len(present))
	}

	for op := range dispatchedOpcodes(t) {
		if !present[op] {
			t.Errorf("%s is routed but is not listed as present in %s. "+
				"Either the opcode does not exist on PS3, or the map needs updating — "+
				"do not assume the PC map or the reference is right about it.",
				op, ps3MapPath)
		}
	}
}

// TestVersionSpecificOpcodesAreNotForbidden keeps the two lists coherent: an
// opcode known to exist in some supported build must not also be listed as one
// that exists in none.
func TestVersionSpecificOpcodesAreNotForbidden(t *testing.T) {
	for op, ver := range opcodeIntroducedIn {
		if why, bad := forbidden[op]; bad {
			t.Errorf("%s is recorded as introduced in v%s but also listed as "+
				"absent from every build (%s); one of the two is wrong", op, ver, why)
		}
	}
}

// TestVersionSpecificOpcodesAreDispatched — recording that an opcode exists is
// only useful if the server answers it. Every entry in the version map should be
// routed, since a real client is known to send it.
func TestVersionSpecificOpcodesAreDispatched(t *testing.T) {
	dispatched := dispatchedOpcodes(t)
	for op, ver := range opcodeIntroducedIn {
		if _, ok := dispatched[op]; !ok {
			t.Errorf("%s exists in v%s but nothing dispatches it; an unanswered "+
				"request/response opcode makes the client retry silently and blocks "+
				"other online UI", op, ver)
		}
	}
}
