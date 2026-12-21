# dsotool fieldstats

Measures what the placeholder fields in the protobuf schemas actually carry:
every field named `unknown_N`, `field_N`, or `fN`, across every captured
message in the corpus, keyed by schema path.

It is the instrument behind `tasks/unknown-fields.md`, made repeatable. The
doc's hand measurements were made from the 2026-08-07/08 corpus; fieldstats
re-derives them from any corpus `dsotool corpus` produces, and its numbers
reproduce the doc's exactly where the doc reports observed values (see
Validation below).

## Usage

```
dsotool fieldstats [-dir corpus] [-bucket NAME]... [-direction c2s|s2c]
    [-max-distinct N] [-show-identified] [-out FILE]
```

| flag | meaning |
|---|---|
| `-dir` | corpus root (default `corpus`) |
| `-bucket` | only walk buckets whose directory name contains this; repeatable, substring match |
| `-direction` | only walk messages whose header direction is `c2s` or `s2c`; default both |
| `-max-distinct` | above this many distinct values, collapse the value list to a summary (default 24) |
| `-show-identified` | include fields `tasks/unknown-fields.md` already rates IDENTIFIED, tagged `[identified]` |
| `-out` | write the report to a file instead of stdout |

Example — the three high-value carriers:

```
dsotool fieldstats -dir corpus \
    -bucket 0x03b8_RequestUpdatePlayerStatus \
    -bucket 0x0397_RequestGetSignList \
    -bucket 0x03d5_RequestGetVisitorList
```

## How it works

Each corpus file is decoded against its bucket's schema message (the same
`schemaLookup`/`parseCapFile` machinery `corpuscheck` uses), then a
protoreflect walk records every placeholder field it meets. Submessages are
followed recursively; the one bytes field that carries a nested message —
`RequestUpdatePlayerStatus.status`, a serialized `AllStatus` blob — is
decoded through the `bytesSubmessages` table in
`cmd/dsotool/fieldstats.go`. Extend that table only with evidence, the way
`internal/server/game/playerdata.go` documents the AllStatus layout.

Buckets with no schema mapping are skipped: the `0x0000_unknown` reply
bucket (responses would need `replies-to` pairing to decode) and unreversed
pushes. Placeholder fields that only ride server responses — e.g.
`BloodMessageData.unknown_8`, and the other players' `MatchingParameter`
inside `SignData` — therefore get no samples here. That matches the doc's
c2s carriers (`tasks/unknown-fields.md:40-41`); its response-side rows
(`tasks/unknown-fields.md:42-43`) come from decoded responses, which
fieldstats does not walk.

## Output format

```
MatchingParameter.unknown_10: {0: 2533, 1: 152}  [identified]
	n=2685 present=2685 absent=0
	carriers: 0x0397(1719) 0x03d5(797) 0x03fa(166) 0x0394(3)
```

- The line is `path: {value: count, ...}`. Numeric values sort ascending;
  non-numeric sort by count. Above `-max-distinct` distinct values the map
  collapses to `{N distinct values, min ..., max ..., top: ...}` (top five
  by count; the range only applies to numerics).
- `n` is the number of containing-message instances walked — the field's
  opportunities. `present` is how many of those serialized the field;
  `absent = n - present`. A field walked but never serialized prints
  `(never serialized)`.
- Repeated fields get a `[]` suffix and an `elements` count (total elements
  seen); `present` counts lists, values count elements. Example from the
  corpus: `StatsInfo.unknown_21[]: {500: 172, 800: 140}` with
  `present=172 elements=312` — 140 two-element lists and 32 one-element
  lists.
- `carriers` attributes each observation to the bucket opcode it came from,
  so a field shared by several messages (MatchingParameter rides four c2s
  carriers) shows its sources.
- `[identified]` marks the fields `tasks/unknown-fields.md` already rates
  IDENTIFIED; they are skipped unless `-show-identified` is given.
- The trailing `== no samples in this run ==` section lists declared
  placeholder fields whose containing message was never walked — widen
  `-bucket`/`-direction`, or accept that response-only fields are out of
  scope.

Values render as: integers/enums decimal; floats 6 significant digits;
short printable strings quoted; bytes as hex when 12 bytes or fewer, else
`<bytes:N>`; empty values `<empty>`.

### A note on `n` versus the doc

`tasks/unknown-fields.md` uses "n" for the number of *observations* of a
field that appeared, and "X blocks" for the containing-message count behind
fields that never appeared — and those block counts are not mutually
consistent (e.g. PlayerStatus "169 blocks" for absent fields, while
unknown_4 was observed 180 times). fieldstats reports both numbers plainly
(`n` = opportunities, `present` = observations), which reproduces the doc's
figures under its own definitions and adds the missing context. The client
does not send partial `AllStatus` blocks: all nine submessages except
`ServerSideStatus` are present in all 3,430 status blobs; the partiality is in
which *fields inside* them get serialized.

## Validation against tasks/unknown-fields.md

Full-corpus run (`-show-identified`), 45 buckets, ~13k messages. Every
distribution the doc reports as observed values matches exactly, including:

| field | doc | fieldstats |
|---|---|---|
| `MatchingParameter.unknown_10` | {0: 2533, 1: 152} | identical |
| `MatchingParameter.unknown_4` | 77 in 2,685 | {77: 2685} |
| `RequestGetSignList.unknown_5/6/7` | 1 (1719) / 1 (1719) / 0 (1719) | identical |
| `RequestGetVisitorList.field_6` | 0 (797) | {0: 797} |
| `PlayerLocation.unknown_5` | n 2,490, min -3.14159, max +3.14159 | present 2490, same range |
| `PlayerStatus.unknown_16` | 17 distinct, 0-80952, n 182 | identical |
| `StatsInfo.unknown_18` | 2,029 distinct, n 2,172 | identical |
| `StatsInfo.unknown_21` | 312 elements, {500,800} x140, {500} x32 | {500: 172, 800: 140}, elements 312 |
| `PhantomTypeCount.unknown_1` | 2/4/11 x169, n 507 | identical |
| `RequestWaitForUserLogin.unknown_1/3/4` | 1 (7) / 1 (7) / 2 (7) | identical |
| `ServerSideStatus.unknown_1` | never sent, 0 of 3,430 | no samples (field 9 absent in all blobs) |

One known difference: the doc counts 1,705 distinct values for
`PlayerLocation.unknown_5`; fieldstats reports 2,061 at 6-significant-digit
float rendering. The range and sample count agree; the difference is
rendering precision, not data.

## Caveats

- Sampling bias: one client build, two machines, three capture batches
  over 2026-08-07/08 (`tasks/live-capture-corpus.md:28-29`), mostly one
  playstyle. Constant values (e.g. `RequestNotifyKillPlayer.field_1: {14:
  18}`) are "constant in this corpus", not proven constants.
- Floats render at 6 significant digits; two float32 values closer than
  that merge into one bucket, so distinct counts for float fields are
  lower bounds.
- Fields aggregate across carriers by schema path. Use `-bucket` to
  separate them when a field means different things in different messages
  (the `carriers` line shows the split).
- The skip list is the doc's 24 IDENTIFIED rows. Commit 628855a ("Identify 39
  placeholder protobuf fields from the capture corpus") says 39; the table
  it documents carries 24, and the table is treated as the source of truth.