# corpuscheck — replaying the corpus against the schemas

`dsotool corpuscheck` is the field-level validation harness for `corpus/`. For
every captured message it answers one question: **does the protobuf schema in
`proto/` describe the wire bytes exactly?** Decode the payload against the
schema, re-encode it, compare byte-for-byte with the capture.

```sh
go run ./cmd/dsotool corpuscheck                 # whole corpus (default -dir corpus)
go run ./cmd/dsotool corpuscheck -bucket 0x0391  # one bucket (repeatable, substring match)
go run ./cmd/dsotool corpuscheck -json           # machine-readable report
go run ./cmd/dsotool corpuscheck -v              # every file's verdict as it runs
```

Exits **1** if any file fails, 0 otherwise — usable as a gate after schema or
generator changes.

## What it checks, per file

1. **Header sanity** — the file's `bytes:` line agrees with the actual payload
   length, and its `opcode:` line agrees with its bucket's opcode. Header
   sanity is checked even for empty payloads: a file whose header claims bytes
   but whose hex section is empty or missing is a truncated file and is
   reported (`warn-header`), not skipped.
2. **Decode** — the `hex:` payload parses as the schema message the bucket is
   named after (`0x0391_RequestCreateBloodstain` →
   `DS2_Frpg2RequestMessage.RequestCreateBloodstain`). The mapping is by name,
   resolved at run time against the three generated schema files.
3. **Round-trip** — the decoded message is re-encoded and compared to the
   capture. Byte equality means the schema carries every field that was sent,
   with the same field numbers, wire types, ordering, and varint encodings.
   A mismatch is one of: a missing or misnumbered schema field, a field the
   capture carries that the schema does not declare, or a non-canonical
   encoding in the capture itself. Re-encoding uses deterministic (canonical
   field-number) order — the generic marshal path otherwise visits fields in
   randomized map order and would produce different bytes on every run.
4. **Unknown fields** — any bytes the payload carries that the schema does not
   declare are reported even when the round-trip happens to be byte-identical:
   the encoder retains undeclared fields verbatim, so byte equality alone
   would let canonically-positioned extras through while the schema describes
   only part of the message.

## Statuses

| status | meaning |
|---|---|
| `pass` | decoded and re-encoded byte-identically, with nothing unknown |
| `fail-decode` | payload does not parse as the schema message (wrong schema, corrupt file, or a format the schema does not cover); unreadable files and bad hex lines are counted here too and listed with status `error` |
| `fail-roundtrip` | parsed, but the re-encode differs; the detail line names the first diverging byte and any payload fields the schema lacks |
| `fail-unknown` | the payload carries fields the schema does not declare (detail lists the field numbers); the round-trip may still be byte-identical if the extras were already canonically positioned |
| `skip-empty` | zero-byte payload and the header agrees — nothing to check |
| `skip-noschema` | bucket has no schema mapping: `0x0000_unknown` (server replies; the response header carries no opcode, so the payload's `*Response` message can only be inferred — `dsotool responsesync` validates these) and the `PUSH_*_unknown` buckets of un-reversed pushes; also a bucket whose name matches no schema message |
| `whitelist` | the schema message has **no fields** — an intentional placeholder for an unreversed opcode. Nothing can round-trip against an empty schema, so these are whitelisted, not failed |
| `warn-header` | payload round-trips, but the file's header disagreed with the payload or bucket; also covers a payload the header claims is non-empty but that is empty or missing (a truncated file) |

## What it does NOT check

- **Nested byte blobs.** Several requests wrap further serialization inside a
  `bytes` field — `RequestUpdatePlayerStatus` (0x03b8) carries the whole
  `AllStatus` tree as field-1 bytes, `RequestCreateBloodstain` carries
  `data`/`ghost_data`, signs carry `player_struct`. The harness verifies those
  blobs survive byte-for-byte, but does not decode them against their inner
  schemas. No inner-schema round-trip exists; `dsotool fieldstats` decodes the
  `0x03b8` `AllStatus` blob for measurement only (`cmd/dsotool/fieldstats.go:81-90`).
- **Response payloads.** All 12,854 `0x0000_unknown` files are skipped here.
  Their schema is the paired request's message name plus `Response`, found
  through the echoed `index:` header; `dsotool responsesync` validates them
  against those schemas (`docs/responsesync.md`).
- **Direction semantics.** The harness checks bytes, not meaning. A file's
  `direction:` header is recorded (and appears in `-json` output) but never
  gates the check — a c2s-named schema is applied to whatever bytes the bucket
  holds.

## Known findings

First full-corpus run (25,851 files, 49 buckets): 12,895 of 12,896
schema-mapped files passed every check. The one failure was
`PUSH_0x03cd_RequestNotifyKillEnemy` (1 file, s2c, 30 bytes), `fail-unknown`
on fields 1–5, because the corpus builder named push id `0x03cd` after the
c2s message `RequestNotifyKillEnemy`. Push `0x03cd` is
`PushRequestRejectVisit` for visitor mode 1 (`0x03C9 + 3*1 + 1`;
`docs/protocol-map-ps3.md` §5.2.3), and the payload carries exactly its five
fields: field 1 = 973 (the push id), fields 2/3 = `player_id`/`unknown_3`,
field 4 = the 16-hex-digit `psn_id` string, field 5 = `type`
(`proto/DS2_Frpg2RequestMessage.proto:1043-1050`;
`tasks/live-capture-corpus.md:193`). `dsotool corpus` now names the bucket
`PUSH_0x03cd_PushRequestRejectVisit` (`cmd/dsotool/corpus.go:719`, commit
`3f58de3`), so a rebuilt corpus maps this payload onto that schema. No run
against a rebuilt corpus is recorded here.

Every other bucket was clean, including the buckets with nested blobs
(0x03b8 status, 0x0391 bloodstain data), the group-encoded 0x03f6, the
1,719-file 0x0397 sign-list bucket, and the six other named push buckets:
the schemas are complete and canonical for every message the captures
exercise.

## Reading the output

The text report is one line per bucket (`schema? / files / pass / dec-fail /
rt-fail / unk-fail / empty / nosch+whitelist / warn`), then a total, then up
to `-maxfail` (default 25) failing files with a one-line diagnosis;
`warn-header` files appear in that list too. A failure
detail like:

```
first divergence at byte 34: capture has field 9 wire 2, re-encode has field 3 wire 0;
fields in capture but not in schema: [9]
```

means the capture carries a field 9 the schema does not declare — the usual
shape of a schema gap. `-json` emits the same data structurally (totals,
per-bucket counts, failure list) for follow-up analysis.

## Provenance

The corpus under test was produced by `dsotool corpus` from PC-client captures
of 2026-08-07/08 (`tasks/live-capture-corpus.md`: 25,851 messages, 49
buckets). Bucket names come from `opcodeNames` in `cmd/dsotool/corpus.go`;
the empty-schema whitelist and the `0x0000_unknown` skip are in
`cmd/dsotool/corpuscheck.go:279-305`.