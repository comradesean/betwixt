# Wire-critical flags — discovered, awaiting PS3-specific verification

Date: 2026-12-20  
Status: **Document only — do NOT implement without PS3-specific evidence**

These flags were discovered during the proto audit (2026-12-20) and represent potential wire-format discrepancies. Per owner ruling, PC-corpus-derived wire-critical findings must be documented but not implemented, to avoid overwriting PS3 work with PC packets.

## Evidence tiers

- **PS3-decomp**: Strong evidence from PS3 BLUS41045 binary analysis (docs/protocol-map-ps3.md)
- **PC-corpus**: Evidence from corpus captures (2026-08-07/08), but corpus is PC-client traffic
- **PS3-binary**: Confirmed by PS3 static analysis, authoritative for PS3 wire format
- **No-corpus**: No evidence from any source

---

## 1. LoginServerInfoResponse field 2: string→varint

**Location**: `proto/Shared_Frpg2RequestMessage.proto`, `RequestQueryLoginServerInfoResponse`  
**Audit**: 01-shared-login-auth, message #2  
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

**Status**: **Document PS3 form, do NOT change schema**. The Go implementation works correctly. Schema change requires owner decision with dual decomp+corpus evidence.

**References**: docs/protocol-map-ps3.md §10 (lines 704-827), internal/server/login/serverinfo.go:43-62

---

## 2. PushMessageId enum: PC opcodes vs live inner ids

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, `PushMessageId` enum  
**Audit**: 03-request-b, Finding F3  
**Evidence tier**: PC-corpus (conflict with enum values)

**Discrepancy**:
The PushMessageId enum carries PC values, but live PS3 traffic shows different inner ids:

| Message | Enum value | Corpus observed | Sample count |
|---------|-----------|----------------|--------------|
| PushRequestVisit | 0x03CF | 0x03CC | 72 files |
| PushRequestRemoveVisitor | 0x03D1 | 0x03CE | 23 files |
| PushRequestRejectVisit | 0x03D0 | 0x03CD | 1 file |

**Current state**: Corpus buckets are named with the enum values, but the actual wire traffic uses different inner ids. The dsotool naming table was corrected (commit dffc848) to reflect the observed values.

**Status**: **Flag — enum values may be PC-specific**. PS3 live traffic shows different values. Do NOT change enum values without PS3-specific verification.

**References**: tasks/live-capture-corpus.md, tmp/proto-corpus/03-request-b.md lines 100, 105, 106

---

## 3. 0x03FB BreakIn attribution conflict

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, BreakIn section comments + PushMessageId enum  
**Audit**: 03-request-b, Finding F1  
**Evidence tier**: PC-corpus vs PS3-binary (conflict)

**Discrepancy**:
- **Proto comments + corpus**: Type-4 break-in pushes "observed live on 0x03FB" (2026-08-08)
- **Corpus**: Bucket `PUSH_0x03fb_PushRequestBreakInTarget` (1 file) exists
- **PS3 binary**: 0x03FB/03FC/03FD are **absent from both v1.00 and v1.10 EBOOTs**
- **PS3 binary**: BreakIn pushes live at 0x03B9-0x03C8 (`0x3B9 + 4*mode + role`)
- **PS3 binary**: "a server that sends 0x03FB will simply never be dispatched by a PS3 client"

**Status**: **Flag — do not edit until provenance of the 0x03FB capture is reconciled**. The field layout of the message itself is confirmed on both opcodes and is not in doubt.

**References**: docs/protocol-map-ps3.md DO-NOT-IMPLEMENT table (lines 21-33), tasks/live-capture-corpus.md:202-207

---

## 4. ServerPing: empty schema vs PS3 full R/R pair

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, `ServerPing`  
**Audit**: 04-request-c-playerdata, message 173  
**Evidence tier**: PS3-binary vs reference (conflict)

**Discrepancy**:
- **Reference (protocol-map.md)**: DS3-only with `required uint32 unknown_1 = 1`
- **PS3 binary**: Registers ServerPing as a **full R/R pair in DS2** (ps3:207, :665 "Present in DS2/PS3 as a full request/response pair", overturning "DS3-only")
- **Our schema**: Empty message

**Status**: **Flag — true payload shape unknown on both sides**. Do not propose field changes without dual decomp+corpus evidence.

**References**: docs/protocol-map.md:582, docs/protocol-map-ps3.md:207, :665

---

## 5. Benchmark/bandwidth messages: empty schema vs PS3 full R/R pairs

**Location**: `proto/DS2_Frpg2RequestMessage.proto`, messages 174-179  
**Audit**: 04-request-c-playerdata, messages 174-179  
**Evidence tier**: PS3-binary vs reference (conflict)

**Discrepancy**:
- **Reference**: DS3-only `Ensure(false)` stubs with un-reversed bodies
- **PS3 binary**: Full R/R handlers at 0x03B7 / 0x038E / 0x038F (ps3:208–209, :246, :666, :668 — same numbers, request/response)
- **Our schema**: Empty messages

**Messages affected**:
- RequestBenchmarkThroughput (+Response)
- RequestMeasureDownloadBandwidth (+Response)
- RequestMeasureUploadBandwidth (+Response)

**Status**: **Flag — empty schemas untested**. PS3 says full pairs exist; shapes unknown. Do not propose field changes without dual evidence.

**References**: docs/protocol-map.md:582, :795, docs/protocol-map-ps3.md:208–209, :246, :666, :668

---

## 6. MatchingParameter field 13: undeclared in schema

**Location**: `proto/DS2_Frpg2RequestMessage.proto` or `Shared_Frpg2RequestMessage.proto`, `MatchingParameter` message  
**Audit**: 04-request-c-playerdata, Finding F5  
**Evidence tier**: PC-corpus (schema-vs-corpus disagreement)

**Discrepancy**:
- **Our proto**: No field 13 declared in MatchingParameter
- **Corpus**: Undeclared field 13 exists when MatchingParameter is embedded in RequestGetVisitorList
  - 797/797 captures show field 13 (value 0)
  - Absent from all 1,888 MatchingParameter instances in other carriers

**Status**: **Flag — schema-vs-corpus disagreement**. The field exists in corpus but not in schema. Do not add field 13 without PS3-specific verification.

**References**: tasks/unknown-fields.md §5.3

---

## 7. PlayerStatus field 18: play_time_seconds misnomer

**Location**: `proto/DS2_Frpg2PlayerData.proto`, `PlayerStatus`, field 18  
**Audit**: 04-request-c-playerdata, Part B  
**Evidence tier**: PC-corpus (strong, 169 files)

**Discrepancy**:
- **Field name**: `play_time_seconds`
- **Actual behavior**: Reads 20200 in 169/169 captures across two characters and 15 hours
- **Value 20200**: Equals `MatchingParameter.calibration_version`
- **Conclusion**: Field 18 is NOT play time; it's a calibration version copy

**Status**: **Wire-safe rename candidate, but deferred**. The field name is a misnomer. Rename is wire-safe (name only) but touches generated-code references. Currently committed as `calibration_version_copy` in ccffa89.

**References**: tasks/unknown-fields.md §5.1 (lines 538–541), tasks/live-capture-corpus.md

---

## 8. PS3 app_version: decimal/hex pair inconsistent, no evidence

**Location**: `proto/Shared_Frpg2RequestMessage.proto` comment (behind `internal/proto/sharedpb/Shared_Frpg2RequestMessage.pb.go`), `docs/ps3-vs-pc.md`, `docs/protocol-map.md`, `docs/proto-kaitai/pc/incoming/frpg2_login_in.ksy`  
**Audit**: Kaitai spec review 2026-12-20 (tmp/kaitai-review-pc.md finding 4)  
**Evidence tier**: **none** — no decomp or capture evidence for either number

**Discrepancy**:
- Every location stated "PS3 DS2 sends 16912640 (0x1020000)"
- 0x1020000 = 16,908,288, NOT 16,912,640; 16,912,640 = 0x1021100
- `docs/protocol-map-ps3.md` (the PS3 decompilation report) never mentions app_version at all
- The Go server does not hardcode a value: it reads the client's app_version and gates it against a configurable range (`DSO_AUTH_APP_VERSION_MIN`/`MAX`)
- PC value 17039619 (0x1040103) is arithmetically consistent — only the PS3 pair is broken

**Status**: **Documented, do not pick a value.** Marked inconsistent-and-unverified in all five locations; neither number changed. Which half (if either) is correct requires ground truth from a real PS3 client.

**Resolution path**: live test with an actual PS3 client (BLUS41045) — observe the app_version the client sends at auth, then correct the pair (or both halves) against that evidence.

**References**: tmp/kaitai-review-pc.md finding 4

---

## Summary

All eight flags represent potential wire-format discrepancies discovered during the proto audit. None have been implemented. Each requires PS3-specific verification before any schema changes:

- **Flags 1-3**: PS3-decomp vs PC-corpus conflicts
- **Flags 4-5**: PS3-binary vs reference conflicts (empty schema vs full R/R pairs)
- **Flag 6**: Schema-vs-corpus disagreement (undeclared field)
- **Flag 7**: Misnomer (already corrected in commit ccffa89)
- **Flag 8**: Unsupported claim (inconsistent decimal/hex pair, no evidence either way)

**Do NOT implement any of these changes without**:
1. PS3-specific evidence (decompilation or binary analysis)
2. Owner decision
3. Dual evidence (corpus + decomp) for field number/wire type changes

---

## Next steps

- [ ] Verify 0x03FB capture provenance (which client/build emitted it)
- [ ] Obtain PS3-specific corpus or live capture to verify PushMessageId enum values
- [ ] PS3 decompilation of ServerPing/benchmark/bandwidth payload shapes
- [ ] Investigate MatchingParameter field 13 presence in RequestGetVisitorList
- [ ] Live test with a real PS3 client to settle the app_version pair (flag 8)
- [ ] All flags remain documented-only until PS3-specific verification is available
