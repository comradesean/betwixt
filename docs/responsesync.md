# responsesync

Validates the server-response half of the message corpus: the s2c messages
the corpus files under `0x0000_unknown`, whose 28-byte header carries no
opcode.

    go run ./cmd/dsotool responsesync                # full-corpus text report
    go run ./cmd/dsotool responsesync -only 0x0397   # feature a few opcode pairs
    go run ./cmd/dsotool responsesync -json          # machine-readable, untruncated

Companion to `dsotool corpuscheck`, which round-trips named buckets
byte-for-byte and deliberately skips `0x0000_unknown`; this subcommand covers
exactly that gap by validating response payloads against their schemas
instead of against original bytes.

## Correlation strategy

A response header is `header_size(4, BE, =12) + opcode=0(4) + index(4, LE)`
plus a 16-byte response header `{0,1,0,0}` written little-endian, meaning
unknown. The only thing in it that says what the response answers is the
message-layer Index at `full[8:12]` (little-endian), which the server echoes
from the request it is replying to (this repository's server does the same:
`internal/frpg/rudp/message.go:238-239`).
`dsotool corpus` used that at ingest time to annotate every response file
with a `replies-to:` line. responsesync re-derives the same pairing from the
corpus itself, independently, and cross-checks:

1. Every c2s file anywhere in the corpus is a request; every s2c file under
   `0x0000_unknown` is a response. Within a session, files are ordered by
   their sequence number (the ingest completion order) and walked in that
   order.
2. Each response is paired with the **most recent preceding request carrying
   the same Index**. "Most recent preceding" is the rule that survives Index
   reuse after the counter wraps.
3. The paired request's opcode (from its bucket or file header) must equal
   the response's `replies-to:` opcode. Disagreement is reported per type as
   an `opcode-disagree` finding.
4. `response.time - request.time` is the server's answer latency. A wrong
   pairing shows up as time running backwards, so negative latencies are
   counted separately.

A second response sharing a request Index (`dup reply indices`) is reported
per type; the corpus contains real polling bursts where a client re-sends
before the first answer arrives, so this is an observation, not an error.

## Validation

The request's schema message name (bucket directory names are the ground
truth for opcode-to-message) plus `"Response"` names the message the payload
should parse as; descriptors come from the three generated schema packages.
Each payload is checked against that descriptor, recursively:

- **structural parse** — a raw wire walk plus a `google.golang.org/protobuf`
  unmarshal cross-check (parse failures exit 1);
- **unknown-field** — fields on the wire the schema does not declare
  (schema gaps); for opcodes with no schema message at all, the field
  numbers seen are reported as the evidence a new schema would need;
- **wire-mismatch** — wire types that disagree with the schema's field kinds
  (groups included; DS2 still uses wire-type-3 groups);
- **required-missing** — proto2 required fields absent from a non-empty
  payload;
- **empty-omits-required** — a schema with required fields whose responses
  arrived empty: server and schema disagree about what "no answer" means.
  Caveat: these protos were reconstructed from RTTI, and `required` may be
  a reconstruction artifact rather than an enforced rule;
- **enum-unlisted** — enum values the schema's enum does not enumerate;
- **field coverage** — per schema field: in how many payload responses and
  how many total occurrences it appears, at which wire types, plus the
  schema fields never observed at all.

Empty payloads are consistent with empty-placeholder schemas and with
schemas whose fields are all repeated/optional; anything else is a finding.

## Flags

| flag | meaning |
| --- | --- |
| `-dir` | corpus directory (default `corpus`) |
| `-only 0xNNNN,...` | feature these opcodes in the report; everything is still validated |
| `-session SUBSTR` | only scan sessions whose name contains the substring; report counts reflect the filtered scope |
| `-json` | full report as JSON (findings never truncated) |
| `-maxfind N` | cap finding kinds listed per type in text mode (default 20; `0` = no cap) |
| `-strict` | exit 1 if any finding was reported, not just parse failures |
| `-v` | per-file log to stderr |

Exit status: 1 on any payload parse failure, any finding with
`-strict`, or a bad `-only` value; 2 on flag-parse errors (unknown flag,
bad `-maxfind` integer); 0 otherwise.

## Output

The text report opens with corpus-wide pairing and payload statistics, then
one block per response opcode:

    0x0397 RequestGetSignList -> RequestGetSignListResponse [matched]
      responses 1719: empty 1570, payload 149 | parse ok 149, fail 0
      pairing 1719/1719, dup indices 155 | latency p50 98.8 p90 101.1 max 154.5 ms (n=1719)
      fields (seen in payload responses):
        1 sign_info   message  repeated  87/149 payloads, 114 occ, wires 2:114
        2 sign_data   message  repeated  75/149 payloads, 95 occ, wires 2:95
      findings: none

Schema states: `matched` (descriptor found), `empty-placeholder` (descriptor
with no fields), `missing` (no `*Response` message for the request),
`unmapped` (response had no `replies-to:` and no pairing). `wires 2:114`
means wire type 2 seen 114 times. Findings carry a category, path (dotted
field-number path into nested messages), field number, count, a hex sample,
and an example corpus file. The report ends with the response schemas never
observed in this corpus. JSON mirrors all of it, including truncation counts.

## Limitations

- The 16-byte response header is not checked: corpus files store only the
  post-header payload.
- `bytes` and `string` field contents are opaque — no inner-structure checks
  (e.g., the 28-byte player blobs inside sign data).
- Nested-message recursion is capped at depth 8 (`depth-limit` finding).
- Required-field findings inherit the RTTI-reconstruction caveat above.
- Pairing correctness rests on file sequence order matching wire order
  within a session; ingest-time seam losses would surface as unpaired or
  mislatency'd responses (none in the current corpus).
- Push messages (12-byte header under wrapper opcode `0x0320`, real push id
  in protobuf field 1) are out of scope; PUSH_ buckets are skipped.
- One capture environment, 79 sessions: "never observed" means never
  observed *here*, and latency numbers describe FromSoftware's PC server during those
  captures (`tasks/live-capture-corpus.md:1-3`), not a general property.
