# Adding a patchable regulation resource (0x038B push guide)

How to add a NEW resource file the server replaces in a running client over
`0x038B RegulationFileUpdatePushMessage` — the job a weapon-damage editor, a shop
inventory editor, or any other "change one game file at runtime" feature would
start with.

This doc is the **procedure**. It deliberately does not duplicate the disassembly:
the canonical RE record — wire fields, holder layout, applier routes, every address
cited below — is `tasks/regulation-push-038b.md`. The file-format side
(PARAM/BND4 layouts) is `docs/regulation-format.md`. Two features are built and
live-verified on this transport today (Majula chest, obelisk); both are
schedule-driven, and both are the templates to copy.

The EBOOT addresses below were established on a **v1.10 client with calibration 0114 loaded** (title screen "Calibrations 1.15", holder reads 11500). The chest, obelisk and boundary re-push were confirmed again on 2026-12-21 on a v1.00 client with calibration 0101 loaded ("Calibrations 1.01", holder 10100). On a different game version, every EBOOT address in the cited record must be re-derived — see "Unresolved tensions" in `tasks/regulation-push-038b.md`.

---

## 1. What already exists — the extension point

The transport machinery is feature-agnostic and complete. A "patchable resource"
is a function that queues whole-file replacements; the pipeline spaces them,
stamps versions, guards concurrency and logs intent. The pieces, all in
`internal/server/game/`:

- **`resourcePushSources()`** (`regulationpush.go:71-78`) — *the* extension
  point. Returns the list of named sources; today exactly two:
  `{"obelisk", s.obeliskPush}` and `{"event_chest", s.eventChestPushes}`.
  Adding a feature is **one line here** plus its producer function. Source order
  is send order: the chest goes last so a run cut short by a disconnect leaves it
  shut rather than open on a stale prize.
- **`resourcePush`** (`regulationpush.go:51-59`) — one queued replacement:
  `feature` (log tag), `path` (the registered key, §3), `data` (whole file bytes).
  A producer returns zero or more; **zero is the normal answer for a disabled
  feature**, which is what makes the schedule dynamic — turning something off
  removes its entries and the rest close up, still correctly spaced.
- **`loginResourcePushes()`** (`regulationpush.go`) — asks every source
  what it wants sent at login and tags each push with its source name.
- **`pushResource()` / `regulationPushEntries()` / `regulationDiffEntry()`**
  (`regulationpush.go`) — envelope and version stamping. Every push, from
  every source, is stamped with `version_required` = `RegulationPushVersionRequired` and
  `version_new` equal to it, so an accepted push leaves the client's version where it was and
  the same config keeps working on every later login. Each push carries the `start_at`/`end_at`
  sentinels (2000-01-01 / 2100-01-01). One entry per push, always — the client accepts at
  most one per pass (§4).
- **`sendResourcePushes()`** (`regulationpush.go`) — sends the queue spaced
  apart: first push after `RegulationPushDelaySeconds` (default 0, set in code), each
  subsequent one after `RegulationPushGapSeconds` (default 2, **fixed in code, not
  an env knob**). Logs the whole schedule before sending it ("resource push
  schedule" line: `feature=path@time`) — the server's account of intent is the
  only record that exists, because every client-side failure is silent.
- **`pushResourceRun()` / `pushRunSpan()`** (`game.go:795-861`) — the one guarded entry into a run per session. Called from the login handler (`boot.go:238-247`) and from `maybeRepushOnScheduleChange()` (`game.go:738-780`), the boundary re-push sweep that fires when the schedule key changes under a connected client. The guard (`runInFlight` + recorded key) makes overlapping runs impossible; a skipped caller keeps its stale key and converges on a later tick. The hold span mirrors the wire spacing plus one gap of margin. The boundary re-push is confirmed live (2026-12-21): with a dates-mode schedule switching at 19:00, the server logged "event schedule boundary crossed" at 19:00:00.057 and "event schedule re-push" for the connected client, sent all three pushes, and without a relog the chest paid the new period's prize and the obelisk showed the new text after a map reload.

A new source gets all of this for free: registration, spacing, guarding,
re-push-on-boundary, logging.

---

## 2. Checklist: add a new patchable resource

1. **Write the producer.** `func (s *Service) myFeaturePush(log *slog.Logger) []resourcePush` —
   return `[]resourcePush{{path: ..., data: ...}, ...}`. Return zero entries when the feature
   is off. Templates: `obelisk.go` (`obeliskPush` — builds its FMG from the schedule's text),
   `eventchest.go:94+` (`eventChestPushes` — builds the two PARAMs).
2. **Register it.** One line in `resourcePushSources()` (`regulationpush.go:71-78`). Ordering
   rule: anything that must not land alone goes last (the chest is last so a truncated run
   leaves it shut). Within one source, order matters too — chest sends the lot file before the
   online-event file.
3. **Choose the destination path** — §3. This is where most of the danger lives.
4. **Build the payload** — §4. Size discipline is not optional on either route.
5. **Pin it with tests.** Layout/size tests are the only regression net, because client-side
   failures are silent: `TestRegulationPushWireFormat` (envelope),
   `TestLoginResourcePushesFollowConfig` (source selection),
   `TestEventChestPayloadsKeepTheirSize`, `TestBuildSvrEventLotParam*` /
   `TestBuildOnlineEventParamLayout` (exact-size reconstruction), `TestObeliskFMGStructure` /
   `TestObeliskFMGRejectsOversize` (FMG shape and the corruption guard).
6. **(If schedule-driven)** add the window to the schedules config and its key component — §8.

Version stamping, spacing, the login hook, the boundary re-push and the logs all come from the
pipeline in §1; a producer never touches them.

---

## 3. Picking the destination path

`path` is **the key the resource is registered under in the client's resource repository** — a
bare file name, but a specific one. It is not the BND4 entry name and not the load-path
template (the FMG below).

**The two routes are asymmetric (CONFIRMED):**

- **PARAM route** (`.param` extension): the client prepends `L"param:/"` itself, so send the
  bare registered key (`OnlineEventParam.param`).
- **FMG route** (`.fmg` extension): **nothing is prepended.** The string must equal the
  registered key exactly (`regulation.fmg`). Two lookalikes are wrong:
  - the BND4 entry name (`regulationEnglish.fmg`) — that is how the file is stored;
  - the load-path template (`text:/Text/English/regulation.fmg`) — that is how it was found at
    boot, not how it is keyed. The template string sits in the string pool a few hundred bytes
    from the real key; a push to it is a silent miss (`tasks/regulation-push-038b.md`, "The
    template string is not the key").
- The registered key for the obelisk FMG is `regulation.fmg`, read out of live memory
  2026-08-07 (`tasks/regulation-push-038b.md`, "The obelisk key").

**Finding an unknown resource's key (the pointer-walk).** With the client running under
RPCS3's debugger, the repository can be enumerated and every key read directly — no guessing:

1. Repository: `repo = *( *(0x1E1D810) + 24 )`. Bucket count at `repo+8`; bucket array at
   `repo+20`, stride 20.
2. The lookup hash is case-folded (A-Z folded) `h = c + h*137` over UTF-16 code units, bucket
   index `h % bucket_count` — the same hash the applier uses at `0x770848`.
3. Each resource object: name (UTF-16) at `+4`, live buffer at `+152`, allocated size at
   `+156`, dirty flag at `+164`. Walking the buckets and printing `+4` yields the full key
   list; cross-check a key by re-hashing it into its bucket.

**Route A caveat (the overlay).** If `repo+172` is non-null, FMG applies go through
`title_patch:/regulation.bnd.dcx` (`0x76BB30`) instead of the plain buffer copy. On the test
client it was non-null and the FMG still applied through the same 1024-byte ceiling. The
extension test / lookup branch at `0x770800`/`0x770848` is dead code in this build. Which
repository Route A's `.fmg` branch searches is still an open item (item 4,
`tasks/regulation-push-038b.md`) — if a push lands for PARAMs but never for FMGs on a fresh
client, suspect this.

**Never sweep candidate FMG paths.** A wrong path that *misses* is a silent skip (the
`beq` at `0x770858`); a wrong path that *hits* another resource is memory corruption — the
1024-byte gate applies to the payload, not the destination (§4) — and the client dies at the
next load. It crashed twice that way on 2026-08-06 (nine candidates in one login). PARAM
probing is safe by contrast: the exact-size rule means a wrong destination is rejected before
any copy. To discover a key, walk the repository (§3 above) or read the disassembly; never spray
candidates.

---

## 4. Building the payload

`diff_data` is **not a diff** — no container, no CRC, no zlib. It is the whole replacement file,
raw, in the resource's native byte order (big-endian throughout).

**PARAM — exact size, reconstruct in code.** The applier compares payload length against the
loaded resource's length and silently rejects any mismatch (`0x770DE4`). Rows cannot be added
or removed; the file is rebuilt with the same row count and layout, changing only the intended
fields. The working pattern (`eventchestparam.go`):

1. Reconstruct the stock file **in code** into fixed-size buffers (row size, header, index
   tail all as named constants — `svrEventLotRowSize`, `onlineEventRowSize`, `paramStringsTail`).
2. Verify the reconstructed stock output **byte-for-byte against a real extraction** before any
   modified copy leaves the tree. (The chest builders were verified against a 0114
   extraction on 2026-12-20; the obelisk FMG against the stock `regulationEnglish.fmg` the same
   day.)
3. Pin the layout with tests (`TestBuildOnlineEventParamLayout`,
   `TestBuildSvrEventLotParamWritesChestRowSlots` / `KeepsStockRows` / `HeaderAndIndex`,
   `TestEventChestPayloadsKeepTheirSize`) so a refactor cannot drift the byte counts.

**FMG — 1024-byte payload ceiling, no destination check.** Neither apply route compares the
payload against the destination buffer; the FMG's destination is 1024 bytes (`resource+156`,
the allocation the client made for it). The gate at `0x76A0F0` (Route A `0x76BB30`, same cap)
bounds the **payload**, so a payload under 1024 can still overwrite a smaller destination if
the path hits the wrong resource — which is the §3 hazard. Build the FMG from scratch with the
header pinned to stock (`obelisk.go`: `obeliskHeader`, string table at `+0x14` → `0x28`, the
applier relocates exactly that one field), enforce a size ceiling in the builder
(`obeliskMaxBytes`; the live text is 489 characters — UTF-16BE, NUL-terminated), and pin the
shape with `TestObeliskFMGStructure` + `TestObeliskFMGRejectsOversize`.

**Stock bytes.** The calibrations directory is gitignored; `docs/game-data.md` records how to
re-extract stock files (`tools/calibration/calibration.py unpack`, then
`tools/gamedata/regparam.py extract`). `regparam.py` refuses length changes on purpose — the
patch-in-place-never-rebuild rule: edit bytes inside a verified extraction, never regenerate a
file and hope its size matches.

---

## 5. Hard constraints (quick list)

- **Exact size for PARAMs** (`0x770DE4`); row count and layout are fixed.
- **≤ 1024 bytes for FMGs** (`0x76A0F0` / `0x76BB30`); the destination is 1024 and is never
  checked — the builder must enforce its own ceiling.
- **One entry per push, one entry per pass.** The applier accepts a single entry per pass (`0x770438` strictly-greater version test, `0x770454` recompute, `0x77049C` destroy-the-list) and destroys the list even when it rejects the entry. Two pushes in one frame: the second is silently dropped. This is why `sendResourcePushes` spaces them (default 2 s, code-fixed). The 2 s gap is sufficient: the three login pushes (`regulation.fmg` at 0 s, `ItemLotParam2_SvrEvent.param` at 2 s, `OnlineEventParam.param` at 4 s) all applied in the same login, observed in four logins on 2026-12-21.
- **`version_new` ≤ 999999** (`0x770418`), and it is **always sent equal to `version_required`**
  (`regulationPushEntries`, `regulationpush.go`) so the holder never moves and the same config keeps working on
  every later login.
- **`start_at` / `end_at` sentinels** — `regulationDiffEntry` stamps 2000-01-01 / 2100-01-01;
  a producer never sets them.
- **Version gate:** the applier requires `version_required` to equal the holder's
  `current_version` (`0x7705A8`) before doing anything. Mismatch = silent no-op (§6).
- **Chest-last ordering** in `resourcePushSources()`, lot-file-before-online-param within the
  chest source.

---

## 6. Verifying that a push landed

**Every client-side failure is silent by design**, and the failure modes are
indistinguishable from outside — wrong size, wrong path, wrong version, wrong repository all
look identical. In rough order of evidence quality:

1. **Holder `current_version`** (`0x1E1D388` → `+0`), read with the RPCS3 debugger or
   memscan (guest memory is at host `0x300000000`; `memscan.exe -proc rpcs3.exe -read ...`).
   The applier writes it at `0x770480`, so a move from 11500 is *something*. But it **proves
   less than it looks**: the write happens after the entry loop and records that an entry
   passed the version/bounds checks — not that its resource was found or overwritten
   (`tasks/regulation-push-038b.md`, "It also means the version bump proves less than it
   looks"). A wrong path with a correct version bumps the counter too.
2. **Visible in-game effect.** The chest is the gold standard — it visibly resets and pays
   out. The obelisk text change is also proven end-to-end on screen (2026-08-07). Note the
   arming caveat: the chest's arm method may only fire when the object registers at map load,
   so a fresh push does not refresh a player already standing in the room; the player must leave
   and return (`game.go:735-737`).
3. **Memory-string probes for FMGs.** Display state is copied at map load, so a room already
   loaded reads "unchanged" on screen even after a successful push — the player must leave and
   return to see the new text. For immediate verification, search guest memory for the pushed UTF-16BE
   string instead (`memscan.exe -proc rpcs3.exe -utf16be "THE PUSH REACHED THE FMG"` found the
   live obelisk buffer at guest `0x312883F0`+0x28).
4. **Server logs record intent only.** The "resource push schedule" line records what the
   server *meant* to send; "regulation push sent" records that it left the socket. Neither is an
   acceptance receipt.

**For non-visual resources (weapon damage, shop inventory) there is no verification method
today.** No visible surface, no counter, no string. Options, in order of preference: find a
readable in-game surface for the edited value (a shop price that displays, a damage number on
screen); probe the loaded resource buffer directly via the repository walk (§3) with memscan;
or add a temporary debug read. Without one, the feature's docs record the gap; a version bump is
not evidence of success.

**Version number source.** `VERSION_REQUIRED` must equal the holder's `current_version`, which is the version of the calibration the client has loaded, not the game build: calibration 0101 gives 10100 and calibration 0114 gives 11500 (the calibration's BND4 stamp at +24 reads `00010100` for 0101/0104, `00010600` for 0107, `00010810` for 0110 and `01001500` for 0114). The game's title screen shows it as "Calibrations X.YY", so the operator reads the value there and sets `DSO_REGULATION_PUSH_VERSION_REQUIRED` from it: "Calibrations 1.01" -> 10100, "Calibrations 1.15" -> 11500. Confirmed 2026-12-21: with 10100 on a "Calibrations 1.01" client every push applied (obelisk text, chest arm, chest prize). The code default is 0, which passes only while the holder is unseeded. The same value selects the chest's lot table (below 11500: calibrations 0101-0113; 11500 and above: 0114; `svrEventLotTableFor`, `eventchestparam.go`). Do **not** look for it on the wire: the "client reports `regulation_version` via `0x03B8`" claim is contradicted by the PC corpus (`PlayerStatus` field 18 = `20200` = `calibration_version`, 169/169 captures) and is recorded as an open question in `tasks/regulation-push-038b.md` §"What to send".

---

## 7. Hazards and recovery

- **Wrong-path FMG that hits = memory corruption.** The client crashes at the next load. Two
  such crashes on 2026-08-06. Recovery is a client restart — the writes are memory-only, the
  stock files on disk are never touched.
- **Silent skips are the normal failure.** A missed lookup costs nothing and reports nothing;
  a negative result isolates nothing. Change one variable at a time and re-read the holder.
- **Version mismatch is silent and permanent until restart** in effect: the holder's
  `current_version` never moves on its own (it is destroyed on network teardown and re-seeded
  at regulation load via `0x76C8D0` → `0x76E7E8`), so a rejected push does not desynchronize
  later logins — but neither does it retry. The boundary re-push sweep (§1) only re-sends on schedule-key
  changes, not on failures.
- **Two pushes in one frame: one is dropped.** Never hand-roll spacing; use the pipeline.

---

## 8. Making it schedule-driven (brief)

The chest and obelisk windows live in the schedules config (`internal/config/schedule.go`:
`Schedule` / `ChestItem` / `ChestPeriod` / `ObeliskState`; JSON at `DSO_SCHEDULE_FILE`, see
`dso.env.example`). A new source reads its window via `activeScheduleIndex`
(`internal/server/game/schedule.go:70`, helpers `chestWindows` :38) and contributes a
component to `scheduleKeyFor` (`schedule.go:139`) — the change-detection contract the
boundary re-push depends on is documented in that function's comment. The two existing modes are
"dates" (default) and "rotation", selected via `DSO_EVENT_SCHEDULE_MODE`; `DSO_EVENT_SCHEDULE_REPLAY_START`
is the rotation anchor knob, not a mode. Add a window type only if the feature needs one.

---

## 9. No file-based push source

A manual `regulation_file` push source (env-driven, arbitrary file off disk) was removed on 2026-12-21
(commit 516c4b2). Code-built, schedule-driven payloads made it redundant, its multi-path sweep is the
crash pattern in §3, and its failure modes were silent. The removed knobs and the reconstruction recipe
are in `tasks/regulation-push-038b.md` §"History: the manual push source (removed 2026-12-21)". A new
resource is a `resourcePushSources()` line and its producer (§2), not env knobs.

