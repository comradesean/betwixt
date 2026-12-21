# Wire-critical flags — discovered, awaiting PS3-specific verification

Date: 2026-12-20  
Status: **Document only — do NOT implement without PS3-specific evidence**

These flags were found while auditing the proto files against the capture corpus (2026-12-20) and are potential wire-format discrepancies. Rule: PC-corpus-derived wire-critical findings are documented, not implemented, so PC packets never overwrite PS3 work.

## Evidence tiers

- **PS3-decomp**: Strong evidence from PS3 BLUS41045 binary analysis (docs/protocol-map-ps3.md)
- **PC-corpus**: Evidence from corpus captures (2026-08-07/08), but corpus is PC-client traffic
- **PS3-binary**: Confirmed by PS3 static analysis, authoritative for PS3 wire format
- **No-corpus**: No evidence from any source

---

## 1. LoginServerInfoResponse field 2: string→varint

**Location**: `proto/Shared_Frpg2RequestMessage.proto`, `RequestQueryLoginServerInfoResponse`  
**Evidence tier**: PS3-decomp (strong), no-corpus (TCP login never captured)

**Discrepancy**:
- **Schema**: `required string server_ip = 2` (PC/SOTFS form, wire type 2)
- **PS3 decompilation**: Three 32-bit VARINT fields, no string field (wire type 0)
  - Parser `0x15E0370` gates every field arm on `WIRETYPE_VARINT`
  - Storage is 4-byte `stw` + `ReadVarint32Fallback` (32-bit, not int64)
  - Codegen hardcodes `0x10` (field 2, VARINT) and `0x18` (field 3); string field 2 would emit `0x12`
  - Consumer: field 2 → `sin_addr.s_addr` verbatim as `(a<<24)|(b<<16)|(c<<8)|d` (no htonl)
  - Failure mode: sending field 2 as length-delimited string (tag 0x12) falls to SkipField, member stays 0 → client dials 0.0.0.0

**Current implementation**: Go server already bypasses the schema via `encodeServerInfoPS3` (internal/server/login/serverinfo.go:43-62), hand-emitting field 1 and field 2 as `protowire.VarintType`, with round-trip decoder and tests.

**Status**: **Document PS3 form, do NOT change schema**. The Go implementation works correctly. A schema change needs dual decomp+corpus evidence.

**References**: docs/protocol-map-ps3.md §10 (lines 704-827), internal/server/login/serverinfo.go:43-62

---

## 2. PushMessageId enum: visitor push values

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, `PushMessageId` enum  
**Evidence tier**: PS3-binary (alias formula) + PC-corpus

The enum gives `PushRequestVisit` = `0x03CF`, `PushRequestRejectVisit` = `0x03D0` and
`PushRequestRemoveVisitor` = `0x03D1`. The corpus carries `0x03CC` (72 files), `0x03CD` (1) and
`0x03CE` (23). This is not a discrepancy. The visitor push block is `0x03C9 + 3*mode + role`
(`internal/server/game/visitor.go:28,41,71`; `tasks/remaining-opcodes.md` §D), with mode 0 Blue
Sentinels, 1 Bell Keepers, 2 Rat (`visitor.go:36`). The enum values are the mode-2 triple; the
corpus values are the mode-1 triple, and every visitor request in the corpus is Bell Keeper traffic
(`tasks/unknown-fields.md` §1). The corpus is PC traffic; the same formula is implemented for PS3
and confirmed live there (`tasks/remaining-features.md` §4).

The dsotool corpus naming table names `0x03CC`/`0x03CD`/`0x03CE` since commit 3f58de3 ("Fix dsotool
corpus bucket naming").

**Status**: **Resolved.** The server computes the per-mode alias (`visitorPushIDFor`) and does not
send the enum value for visitor pushes.

**References**: tasks/live-capture-corpus.md, internal/server/game/visitor.go:26-72

---

## 3. 0x03FB BreakIn attribution

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, BreakIn section comments + PushMessageId enum  
**Evidence tier**: PC-corpus + PS3-binary

The corpus holds one `PushRequestBreakInTarget` on `0x03FB` (`type = 4`) and six on `0x03B9`
(`type = 0`). Every capture in the corpus is from the PC/Steam client
(`tasks/live-capture-corpus.md`), so `0x03FB` is PC behaviour. The PS3 binary has no
`0x03FB`/`0x03FC`/`0x03FD` in v1.00 or v1.10; its BreakIn pushes are `0x03B9`–`0x03C8`
(`0x3B9 + 4*mode + role`), and a PS3 client never dispatches `0x03FB`
(`docs/protocol-map-ps3.md:22-33`; `internal/server/game/opcodes_test.go:37`). The message's field
layout is confirmed on both opcodes.

**Open**: which alias a PS3 client uses for a `BreakInType` 4 break-in. The PS3 block is 16
aliases wide, modes 0-3; `0x3B9 + 4*4` is `0x03C9`, the first Visitor alias.

**Status**: **Provenance resolved.** Do not edit the proto comments toward `0x03FB` for PS3.

**References**: docs/protocol-map-ps3.md DO-NOT-IMPLEMENT table (lines 22-33), tasks/live-capture-corpus.md:201-207

---

## 4. ServerPing: empty schema vs PS3 full R/R pair

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, `ServerPing`  
**Evidence tier**: PS3-binary vs reference (conflict)

**Discrepancy**:
- **Reference (protocol-map.md)**: DS3-only with `required uint32 unknown_1 = 1`
- **PS3 binary**: Registers ServerPing as a **full R/R pair in DS2** (ps3:207, :665 "Present in DS2/PS3 as a full request/response pair", overturning "DS3-only")
- **Schema**: Empty message

**Status**: **Flag — true payload shape unknown on both sides**. Do not propose field changes without dual decomp+corpus evidence.

**References**: docs/protocol-map.md:582, docs/protocol-map-ps3.md:207, :665

---

## 5. Benchmark/bandwidth messages: empty schema vs PS3 full R/R pairs

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, messages 174-179  
**Evidence tier**: PS3-binary vs reference (conflict)

**Discrepancy**:
- **Reference**: DS3-only `Ensure(false)` stubs with un-reversed bodies
- **PS3 binary**: Full R/R handlers at 0x03B7 / 0x038E / 0x038F (ps3:208–209, :246, :666, :668 — same numbers, request/response)
- **Schema**: Empty messages

**Messages affected**:
- RequestBenchmarkThroughput (+Response)
- RequestMeasureDownloadBandwidth (+Response)
- RequestMeasureUploadBandwidth (+Response)

**Status**: **Flag — empty schemas untested**. PS3 says full pairs exist; shapes unknown. Do not propose field changes without dual evidence.

**References**: docs/protocol-map.md:582, :795, docs/protocol-map-ps3.md:208–209, :246, :666, :668

---

## 6. MatchingParameter field 13: undeclared in schema

**Location**: `proto/DS2_Frpg2RequestMessage.proto` or `Shared_Frpg2RequestMessage.proto`, `MatchingParameter` message  
**Evidence tier**: PC-corpus (schema-vs-corpus disagreement)

**Discrepancy**:
- **Proto**: No field 13 declared in MatchingParameter
- **Corpus**: Undeclared field 13 exists when MatchingParameter is embedded in RequestGetVisitorList
  - 797/797 captures show field 13 (value 0)
  - Absent from all 1,888 MatchingParameter instances in other carriers

**Status**: **Flag — schema-vs-corpus disagreement**. The field exists in corpus but not in schema. Do not add field 13 without PS3-specific verification.

**References**: tasks/unknown-fields.md §5.3

---

## 7. PlayerStatus field 18: play_time_seconds misnomer (renamed)

**Location**: `proto/DS2_Frpg2PlayerData.proto`, `PlayerStatus`, field 18  
**Evidence tier**: PC-corpus (strong, 169 files)

**Discrepancy**:
- **Former field name**: `play_time_seconds`
- **Actual behavior**: Reads 20200 in 169/169 captures across two characters and 15 hours
- **Value 20200**: Equals `MatchingParameter.calibration_version`
- **Conclusion**: Field 18 is NOT play time; it's a calibration version copy

**Status**: **Renamed** to `calibration_version_copy` (`proto/DS2_Frpg2PlayerData.proto:162`) in commit 6203fa9 ("Clean proto schemas and regenerate code"). Name-only change; wire-safe.

**References**: tasks/unknown-fields.md §5.1, tasks/live-capture-corpus.md

---

## 8. PS3 app_version: decimal/hex pair inconsistent, no evidence

**Location**: `proto/Shared_Frpg2RequestMessage.proto` comment (behind `internal/proto/sharedpb/Shared_Frpg2RequestMessage.pb.go`), `docs/ps3-vs-pc.md`, `docs/protocol-map.md`, `docs/proto-kaitai/pc/incoming/frpg2_login_in.ksy`  
**Found**: review of the PC Kaitai specs, 2026-12-20  
**Evidence tier**: **none** — no decomp or capture evidence for either number

**Discrepancy**:
- Every location stated "PS3 DS2 sends 16912640 (0x1020000)"
- 0x1020000 = 16,908,288, NOT 16,912,640; 16,912,640 = 0x1021100
- `docs/protocol-map-ps3.md` (the PS3 decompilation report) never mentions app_version at all
- The Go server does not hardcode a value: it reads the client's app_version and gates it against a configurable range (`DSO_AUTH_APP_VERSION_MIN`/`MAX`)
- PC value 17039619 (0x1040103) is arithmetically consistent — only the PS3 pair is broken

**Status**: **Documented, do not pick a value.** Marked inconsistent-and-unverified in all five locations; neither number changed. Which half (if either) is correct requires ground truth from a real PS3 client.

**Resolution path**: live test with an actual PS3 client (BLUS41045) — observe the app_version the client sends at auth, then correct the pair (or both halves) against that evidence.

**References**: docs/ps3-vs-pc.md, docs/protocol-map.md, docs/proto-kaitai/pc/incoming/frpg2_login_in.ksy

---

## Summary

Eight flags were raised in the proto audit. Flag 7 is implemented (the rename). Flags 2 and 3 are
not PS3 discrepancies. The rest stay documented-only until PS3-specific evidence exists:

- **Flag 1**: PS3-decomp vs PC schema; handled in code (`encodeServerInfoPS3`)
- **Flags 2-3**: Resolved (PC/PS3 alias layout, not schema errors); flag 3 keeps one open question
- **Flags 4-5**: PS3-binary vs reference conflicts (empty schema vs full R/R pairs)
- **Flag 6**: Schema-vs-corpus disagreement (undeclared field)
- **Flag 7**: Misnomer, renamed in commit 6203fa9
- **Flag 8**: Unsupported claim (inconsistent decimal/hex pair, no evidence either way)

**Do NOT implement any open flag without**:
1. PS3-specific evidence (decompilation or binary analysis)
2. Dual evidence (corpus + decomp) for field number/wire type changes

---

## Next steps

- [x] 0x03FB capture provenance — PC client (flag 3)
- [x] PushMessageId visitor values — explained by the alias formula (flag 2)
- [ ] Which alias, if any, a PS3 client uses for a `BreakInType` 4 break-in (flag 3)
- [ ] PS3 decompilation of ServerPing/benchmark/bandwidth payload shapes
- [ ] MatchingParameter field 13 presence in RequestGetVisitorList
- [ ] Live test with a real PS3 client to settle the app_version pair (flag 8)
- [ ] Open flags remain documented-only until PS3-specific verification is available
