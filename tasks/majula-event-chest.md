# The Majula event chest

**Armed live 2026-08-06; scheduled prizes claimed live 2026-12-21.** On 2026-08-06 the pushed `OnlineEventParam.param` armed the chest, which reset visibly and paid a Torch (`60420000`), the stock content of `ItemLotParam2_SvrEvent[10045500]`: that claim was the arm-only path, not a pushed prize. Scheduled prizes were first claimed on 2026-12-21, after commit 688a469 made the pushed lot table match the size of the client's calibration (see "Live results (2026-12-21)" below).

The full chain, every step now observed rather than inferred:

```
server pushes 0x038B carrying a replacement OnlineEventParam.param,
  with version_required = the loaded calibration's version (11500 for 0114)
    -> listener at PushMessageManager+76 fires
    -> RegulationDiffHolder::Append queues the 88-byte record
    -> the per-frame applier reloads OnlineEventParam.param in place
    -> row 0, u16 at +2, goes 0 -> 1
    -> chest arm method 0x58E360: stored(0) >= threshold(1) is now FALSE
    -> chest arms and visibly resets
    -> claim reads ItemLotParam2_SvrEvent[10045500] -> Torch x1 (stock lot)
```

Two open items closed by that run: the applier's resource repository **is** the one the chest's
threshold reader uses (they are reached through different globals and might not have been), and
**GATE A was already satisfied** — no separate condition to solve.

The prize is `ItemLotParam2_SvrEvent` row `10045500`, which the builder writes from the schedule's
`items` array — changing a prize means editing the period, not a file. The pushed payload must stay
the size the client loaded, so rows can be rewritten but not added. To re-arm the chest, push a
higher threshold — the claim writes the threshold into the per-object counter, so each bump reopens
it exactly once. That is the weekly rotation, and the server drives it.

See `tasks/regulation-push-038b.md` for the transport and `docs/item-ids-0114.md` for the menu of
1888 item ids calibration 0114 defines.

## The rotation, implemented

`internal/server/game/eventchest.go`, sent at login. Off unless a schedule file is configured —
empty `DSO_SCHEDULE_FILE` (the default) leaves the chest shut and the world stock.

```
DSO_SCHEDULE_FILE=config/schedules/majula-events-schedule.json # shipped reference schedule: 12 dated
                                                               # chest periods, each naming its prize
DSO_EVENT_SCHEDULE_MODE=dates                                  # dates = literal [start, end) windows;
                                                               # rotation loops the timeline from
                                                               # DSO_EVENT_SCHEDULE_REPLAY_START
DSO_MAJULA_EVENT_LOCKOUT_COUNTER=1000                          # threshold-ladder base (default 1000)
```

Per period it computes `index`, then pushes two PARAM payloads, both
reconstructed byte-exact in code (`internal/server/game/eventchestparam.go`)
rather than read from operator-extracted files — no stock copies, no extra
env vars:

1. `ItemLotParam2_SvrEvent.param` built from the stock table for the client's calibration, with row `10045500`'s slots set to the active period's `items` from the schedule file. Calibrations 0101-0113 carry a 28-row, 3876-byte table; 0114 carries a 32-row, 4420-byte table (adds rows 11250, 11260, 11270, 11280 and a second slot in 11030, 11180, 11190, 11200, 11220). `DSO_REGULATION_PUSH_VERSION_REQUIRED` selects the table: below 11500 the 0101-0113 table, 11500 and above the 0114 table (`svrEventLotTableFor`, `eventchestparam.go`). The push log line carries `lot_bytes`.
2. `OnlineEventParam.param` with row 0's `u16` at `+2` set to `base + index`

**Two pushes, not two entries in one push.** The applier accepts exactly one entry per pass and
destroys the rest (`0x770454` recomputes `cr4` after each accept; `0x77049C` frees the list;
`tasks/regulation-push-038b.md`), so each payload is its own push, spaced
`RegulationPushGapSeconds` (2 s, fixed in code, `internal/config/config.go:259`) apart. There is no
version sweep: the push keeps the client's regulation version where it is (VersionNew defaults to
VersionRequired, `regulationpush.go:189-192`), so the holder never moves.

**The lot is pushed first.** If only one lands, the chest stays shut rather than opening on the
wrong prize.

At login the server sends three pushes 2 s apart: `regulation.fmg` (obelisk) at 0 s, `ItemLotParam2_SvrEvent.param` at 2 s, `OnlineEventParam.param` at 4 s. All three applied in the same login in four logins on 2026-12-21, so the 2 s gap is sufficient and the chest and obelisk land in one login.

### Live results (2026-12-21)

Client: RPCS3, BLUS41045 v1.00, title screen "Calibrations 1.01", `DSO_REGULATION_PUSH_VERSION_REQUIRED=10100`, server at commit 688a469. Each claim: leave and re-enter the mansion basement, open the event chest (object `10045510`). Claimed prizes:

- Divine Blessing `60105000` ×1 (threshold 3000).
- Elizabeth Mushroom `60035000` ×3, Wilted Dusk Herb `60060000` ×2 and Poison Stone `61100000` ×5 in one claim (threshold 4000).
- Twinkling Titanite `61000000` ×2 (threshold 5000).
- Smooth & Silky Stone `50880000` ×5 (threshold 5001).

The two chests share coordinates: the first open in that session gave the Soul Vessel from the ordinary chest (object `10045500`, lot `10045600`).

Before commit 688a469 the server built only the 0114 lot table. On a 0101 client the 4420-byte lot was discarded (size mismatch with the loaded 3876-byte table) while the 96-byte `OnlineEventParam.param`, the same size in every calibration, applied, so the chest armed and paid its stock Torch.

Boundary re-push works on a connected client. With a dates-mode schedule switching at 19:00, the server logged "event schedule boundary crossed" at 19:00:00.057 and "event schedule re-push" to the online client and sent all three pushes; without a relog the chest paid the new period's prize (Smooth & Silky Stone ×5, threshold 5001), and the obelisk showed the new text after a map reload.

### The threshold base: `DSO_MAJULA_EVENT_LOCKOUT_COUNTER`

The threshold must exceed the per-object claim counter, and **nothing reports that counter**. It is
written from the threshold on each claim, so it equals the last threshold successfully claimed on
that save. The base no longer has to be set by hand: each period pushes base+ordinal (dates mode)
or base+cycle*n+ordinal (rotation), which outruns any threshold a previous period wrote, and the
base covers what was already claimed before the schedule was switched on. (The old
base of 2 was right during bring-up, where 1 was spent on the first live test.)

If the chest stops arming, that counter has caught up with the ladder — raise
`DSO_MAJULA_EVENT_LOCKOUT_COUNTER`.

Each claim writes the claimed threshold into the counter, so after a server restart the same period stays claimed on that save. A further claim on the same save needs a higher `DSO_MAJULA_EVENT_LOCKOUT_COUNTER` or the next ladder step; the 2026-12-21 claims used 3000, 4000, 5000 and 5001.

**Answered: the counter survives a game restart.** A fixed threshold therefore re-arms the chest
once ever, not once per boot. NG+ is the only in-period reset; the exact save location remains
open (see "Still unknown" below).

---

## How it was found

The chest is identified, the prize lives in one param row, and the gate that keeps it shut is a
threshold in a second param row that is zero in every archived regulation file.

---

## THE GATE (found 2026-08-06)

The live test was run: a calibration was authored putting Agape Ring (`42000000`) into
`ItemLotParam2_SvrEvent[10045500]`, signed, served, downloaded and installed — the client verified
the project's signature, so the authoring pipeline works end to end. **The chest gave a Soul Vessel**,
i.e. lot `10045600`, the *ordinary* object's lot. The event object never participated.

Diffing both rows of `MapObjectInstanceParam_m10_04_00_00.param` (128 rows, table at `0x34`, stride
40) shows they are identical **except** the selector byte `+0x18` (`1c` vs `24`) and the lot id
`+0x24`. No enable flag, event-flag id, time window or condition field differs. **The gate is not in
the object data.** It is in the component code behind selector `0x24`.

### `0x58E360` — the arm/refresh method

```
this->armed = 0
r3 = *(world + 3368)
if (r3 && *(r3 + 34) == 0)        return          // GATE A - secondary, UNIDENTIFIED
threshold = OnlineEventParam[0].u16[1]            // bytes +2..+3, read via 0x66F1D8
stored    = 0x5B6318(mgr, objKey)                 // per-object u16, 0 by default
if (stored >= threshold)          return          // GATE B - 0 >= 0 is TRUE
0x58FF10(this, 1)                                 // enable the item
this->armed = 1
```

`0x58E228` (tick) requires `armed != 0`, and on claim calls `0x5B63D0(mgr, objKey, threshold)` —
**storing the threshold into the per-object counter**, so `stored >= threshold` holds forever after.

**That is a claim latch.** Bump the threshold and the chest re-arms exactly once. It accounts for
the weekly rotation, "once per character" — the community's "per account" shorthand, the latch
living in the per-character save — "re-closes if you opened it before that week", and the NG+
reset, with **no network message involved at all**.

`OnlineEventParam` row 0 is `00000000000000000000000000000000` — byte-identical in all ten
calibrations and both disc regulations. Threshold = 0, so the chest can never arm. This predicts the
live result exactly.

### How `OnlineEventParam` was identified (traced, not inferred)

- `0xA5F484` = `GetOnlineEventParamPath()` → string `param:/OnlineEventParam.param` @ `0x1881208`
  (its only pointer slot, `0x1D26600`).
- Called from `0x66F6A0`, which stores the resource via `0x56A118` into **holder+24**
  (siblings: NetworkParam→+8, NetworkAreaParam→+16, NetworkMessageParam→+32).
- `0x66F1D8` reads `*(r4 + 24)` where `r4 = *(0x1E1EAB4 + 32)` — **the same slot**. Same compilation
  unit as `0x66F6A0`.
- `0x66F1D8` is a PARAM row-0 reader: `+10` = rowCount, `+68` = row[0].dataOffset, memcpy 16 bytes;
  zero-fills and returns untouched if the resource is missing, state `!= 2`, or rowCount `== 0`.
  Those offsets match §8 of `docs/regulation-format.md`.
- Corroboration: of the 12 params in the v1.10 regulation with 16-byte rows, `ONLINE_EVENT_PARAM` is
  the **only one with exactly one row at id 0**, and the string sits in the network param group.

**Confidence: high.**

### Still unknown

- **GATE A**, `*(world+3368)+34` — a second boolean. Satisfied in practice: the 2026-08-06 push
  armed the chest with no other condition (L20-22). What it represents is unidentified.
- Where in the save the per-object counter (8 slots at `+4964..+4992`) lives. It is save-side: it
  survives restarts and no network message carries "claimed".
- The `+0x2C` `_SvrEvent` table reader. The earlier scan was **unsound**: the loader at `0x56A320` is
  reached via `0xA5EE4C` which does `addi r3,r3,12`, so relative to the repository pointer the slots
  are `+0x28/+0x30/+0x38`. Corrected and re-run, the scan found no `_Chr` or `_Other` reads either —
  and those must exist — so the seed does not survive to use sites. **Inconclusive, not negative.**

### Why `0x038B` carries the weekly data

`OnlineEventParam` row 0 **and** `ItemLotParam2_SvrEvent[10045500]` are static across all ten
published calibrations, including 0109 (2014-06-05) and 0110 (2014-07-08), which land on event
dates, yet the event ran. The weekly data therefore did not travel in the S3 calibration channel.
`0x038B RegulationFileUpdatePushMessage`, with inline `diff_data`, is the only message in the
client's 214-class set that can carry it.

`0x038B` is confirmed end to end (`tasks/regulation-push-038b.md`): the client applies a pushed
resource on the next frame, in memory, with no restart, so `OnlineEventParam.param` can be replaced
at runtime without touching the calibration channel. Per-diff `start_at`/`end_at` scheduling of the
rotation is unsupported but not refuted: no reader was found, and the search could not have seen an
address-taken comparison.

Constraint that matters here: the pushed payload must be **exactly the same size** as the loaded
resource. Flipping the `u16` at `OnlineEventParam` row 0 `+2` qualifies. Creating a missing row does
not.

### Key addresses (v1.10)

Component CU `0x58D960`–`0x58E4E0`; vtable `0x1CA0BC0`; class descriptor `0x1E1C5FC` (ptr at
`0x1E1C5F4`); register `0x58DD5C`; unregister `0x58DE3C`; tick/claim `0x58E228`; **arm/gate
`0x58E360`**; threshold reader `0x66F1D8`; counter read `0x5B6318` / write `0x5B63D0`; enable-item
`0x58FF10`; gate-A predicate `0xB5338C`.

---

## The chest

**Majula is `m10_04_00_00`.** (`10020000` is Things Betwixt.)

The mansion holds **two chest objects at identical coordinates**, both model `o04_0230`, entries
#563/#564 of `map\m10_04_00_00\m10_04_00_00.msb`:

| object | MSB name | selector byte `+0x18[0]` | item lot `+0x24` | contents |
|---|---|---|---|---|
| `10045500` | `o04_0230_0000` | `0x1C` — shared with 167 objects | `10045600` | Soul Vessel ×1 |
| **`10045510`** | `o04_0230_0001` | **`0x24` — unique across all 3641 map objects** | **`10045500`** | see below |

Lot `10045500` exists in **two** tables:

| table | contents |
|---|---|
| `ItemLotParam2_Other` | Rubbish ×1 (`60510000`) |
| **`ItemLotParam2_SvrEvent`** | **Torch ×1 (`60420000`)** |

It is the **only** map-object lot id present in `_SvrEvent` — everything else there is `11000`–`11280`
or `9000000x`. So `10045510` is the event chest and `10045500` is the ordinary Soul Vessel one.

Supporting fact: `MapObjectInstanceParam.+0x24` is the item lot id, validated by 889 of 924
non-zero values across all maps resolving to real `ItemLotParam2_Other` rows.

## What this corrects

- **The chest is NOT `ResultEventParam`-gated.** All 82 rows read; none references either lot.
  That table binds the `11xxx` lots, which are post-session and covenant rewards — Awestone,
  Sunlight Medal, Token of Fidelity, Human Effigy, Bonfire Ascetic. The results screen, not a chest.
- **No scripting is involved.** The three ids appear in exactly two files across the whole v1.10
  archive set, in none of the 584 EzState scripts, and nowhere as immediates in the executable.
  Native component behaviour over param data.
- **The chest is not empty because a result event never fires.** That reading came from the wrong
  table.

## The prize never came through the calibration channel

`ItemLotParam2_SvrEvent[10045500]` is **Torch ×1 in all thirteen archived regulation files** —
calibrations 0101 through 0114, disc v1.00, patch v1.00, and patch v1.10. The historical weekly
prizes (Petrified Something ×3, Twinkling Titanite ×2, Cracked Red Eye Orb ×5, Bonfire Ascetic ×4,
Smooth & Silky Stone ×5, Murakumo) are all trivially expressible as an `ITEM_LOT_PARAM2` row, so
the delivery vehicle was almost certainly **a regulation carrying a different row `10045500`** —
one never obtained.

### Prize quantities

The weekly prizes carried quantities, and an `ITEM_LOT_PARAM2` row has a per-slot quantity byte at
`+0x04` (`docs/regulation-format.md` section 8.1). The shipped event lots sit at quantity 1
(confirmed against the extracted stock file on 2026-12-20), so the official pushes almost
certainly wrote that byte along with the item id. The schedule now carries an optional `quantity`
field per item (default 1, validated 1–255) and the builder writes it to the slot's `+0x04+j`
byte.

The quantity byte at `+0x04+j` is confirmed by claim on 2026-12-21: Elizabeth Mushroom ×3, Wilted Dusk Herb ×2, Poison Stone ×5, Twinkling Titanite ×2 and Smooth & Silky Stone ×5 each arrived in the scheduled count ("Live results (2026-12-21)" above).

### Multiple items per period

The format supports up to ten items per lot row, and the official history carried more than one
item in some weeks: Poison Stone + Bleed Stone (Jul 1–8 2014), Elizabeth Mushroom + Wilted Dusk
Herb (Jul 8–15 2014, each ×3 per the wikidot table), and the four-weapon finale (Feb 5–12 2015).
A player video shows all four finale reskins looted from the same chest, so the finale was
simultaneous — that much is settled.

The schema now carries `items` (1–10 entries, each `{item, quantity?}`) per period, and the
builder writes each item into its own slot: id at `+0x2C+4j`, quantity at `+0x04+j`, enable flag
`1` at `+0x22+j`, weight `1.0` at `+0x54+4j`. Slots beyond the item count keep the stock sentinel
(id 10, zero quantity/enable/weight). The header bytes are untouched: the chest's own stock row is
class `03 01`, the same class as the four 0114 upgrade lots that gained a second enabled slot
(11030, 11190, 11200, 11220 — each with two slots at weight 1.0).

A class `03 01` row with several enabled weight-1.0 slots pays every item in one claim, not a weighted single pick: the three-item period (Elizabeth Mushroom ×3, Wilted Dusk Herb ×2, Poison Stone ×5) paid all three in one claim on 2026-12-21 ("Live results (2026-12-21)" above).

**Open question — simultaneous vs sequential for the July weeks.** No source records per-day
dates for the Poison/Bleed and Elizabeth/Herb weeks: the wikidot table and the official page
captures list one week-range per item pair, and the research notes explicitly flag "no evidence
yet of the chest changing more often than weekly." The fixture seeds both items for each July
week (the video-proven finale included), so if those weeks were actually sequential pushes on
different days, the fixture's dates are wrong and the periods should be split. The wiki's own
mechanics note ("the Soul Vessel is still available when other special items are added") points
toward multi-item chests being normal, which supports seeding. If a 2014 player report or a
Wayback capture of the treasurebox page from those weeks ever surfaces, it settles the question;
until then the ambiguity is recorded here and in the fixture's notes.

## No message can grant an item

An exhaustive inventory of the client's protobuf classes — 214 of them, from the contiguous
`GetTypeName` string run at `0x190BF5F`–`0x190FBD1` — finds **no message anywhere carrying an item
id, a lot id, an event flag or a grant**. The only item-bearing message is `RequestNotifyBuyItem`,
which is client→server telemetry.

**So the only server→client path that can change the chest is a regulation swap.**

## The two pushes

### `0x038C PlayerInfoUploadConfigPushMessage` — ruled out, do not implement

```proto
1 push_message_id
2 config -> PlayerStatusUploadConfig { 1 element_id_list (repeated uint32), 2 upload_period }
3 char_data_upload_period
4 enemy_kill_upload_period          // all four required
```

Handler `0x15F4580`. It parses, copies the id list to a local vector, applies **lower bounds only**
(`upload_period >= 5`, `char_data >= 60`, `enemy_kill >= 5`), and makes one virtual call. No file
I/O, no crypto, no save data, no globals. It has no field capable of carrying an item, a file or a
flag. **It is upload scheduling and nothing else.**

The proto's field names were the reference's guesses; the real ones are `element_id_list` and
`upload_period`, now fixed. There is no upper clamp.

### `0x038B RegulationFileUpdatePushMessage` — the mechanism (confirmed)

```proto
1 push_message_id
2 update_msg -> RegulationFileUpdateMessage { 1 diff_data_list (repeated RegulationFileDiffData) }

RegulationFileDiffData:
  1 importance          2 target_regulation_version
  3 path (string)       4 diff_data (bytes)
  5 start_at (DateTime) 6 end_at (DateTime)      7 (varint, never read)
```

Handler `0x15F74B8`. **The diff bytes are carried inline** — no separate download. The handler
defaults `start_at` to 2000-01-01 and `end_at` to 2100-01-01 via `cellRtc`; no reader for either
was found (`tasks/regulation-push-038b.md`, "`start_at` / `end_at`").

It marshals into an 88-byte-per-entry vector and makes one virtual call to the listener at
manager+76: installer `0x6DDF14`, delegate `0x6DC598`, ending in `RegulationDiffHolder::Append`
(`0x772420`) (`tasks/regulation-push-038b.md`, "The listener at manager+76 — FOUND").

**The client never sends `RequestGetRegulationFile`.** Its ctor `0x163A840` has zero
direct callers anywhere in `.text`, against a control test where `RegulationFileUpdateMessage`'s
ctor is correctly found being called from the `0x038B` handler. Consistent with the diff being
inline. Do not implement it.

## The per-account limit is a per-character latch, held client/save-side

**OPEN QUESTION (2026-12-21): the `regulation_version`-on-the-wire claim is unverified.** An
earlier revision of this section stated that `PlayerStatus` carries a **`regulation_version`**
field, reported to the server in `RequestUpdatePlayerStatus` (`0x03B8`) — "exactly what a server needs to
decide whether to push a diff." No PS3 wire analysis supports it, and the PC corpus contradicts
the obvious candidate: `PlayerStatus` field 18 (formerly `play_time_seconds`) reads `20200` in
169/169 captures across two characters and 15 hours, and `20200` is `MatchingParameter.calibration_version`,
not a regulation version (`tasks/live-capture-corpus.md`, `tasks/unknown-fields.md` §5.1,
`tasks/wire-critical-flags.md` §7; the proto now comments it `calibration_version_copy`). Whether
field 18 is the calibration copy or an unidentified second field exists is open; the server's
actual version source is the holder's `current_version`, the loaded calibration's version (10100 on a "Calibrations 1.01" client, 11500 on 0114), configured as
`DSO_REGULATION_PUSH_VERSION_REQUIRED` (`dso.env.example:68` ships 11500, which fits only calibration 0114 clients). See the open question in `tasks/regulation-push-038b.md`
§"What to send".

Beyond that, **no message carries "already claimed"** — and none needs to. The latch is the
per-object counter in the save (THE GATE above), so "once per account" is community shorthand for
a per-character latch: the threshold comparison runs client-side against the save, and the server
needs no enforcement and tracks no claims. Caveat: persistence is settled behaviorally — the
latch survives restarts and nothing on the wire carries "claimed" — but the exact save location
of the counter is still open.

## The authored-calibration test (result: Soul Vessel)

Result: the chest gave a Soul Vessel — the "runtime gate exists" branch below. The gate is
`OnlineEventParam` row 0 (THE GATE, above). The test plan:

**Author a calibration changing only `ItemLotParam2_SvrEvent` row `10045500`** to something
unmistakable — Bonfire Ascetic (`60527000`) ×4 is one of the real historical prizes — leaving every
other byte identical. Calibrations can be authored end to end; see
`tasks/calibration-reverse-engineering.md`.

Then open the chest.

- **Chest gives it** → the mechanism is entirely local regulation data, no server message is needed,
  and the question is closed. `0x038B` becomes only an optimisation (updating without a reboot).
- **Chest gives Rubbish or a Soul Vessel** → a runtime gate exists, and `0x038B` is next: its payload
  is now fully known, so set `start_at` in the past, `end_at` in the future, and
  `target_regulation_version` to the holder's `current_version`, which is the loaded calibration's version (10100 for "Calibrations 1.01", 11500 for 0114). `PlayerStatus` field 18 is the `calibration_version` copy (`20200`), not this value, and the applier silently rejects a mismatch; see `tasks/regulation-push-038b.md` §"What to send".

Two practical notes for the live test:

- Target object **`10045510`**, the far-side chest of the pair. `10045500` is the ordinary Soul
  Vessel one.
- Chest state resets on NG+ but **not** via Bonfire Ascetics, so use a character that has not
  opened it.

## Not established

- **The code that reads the `+0x2C` (`_SvrEvent`) table pointer.** The arm condition is known
  (THE GATE, `0x58E360`). Traced as far as: class name string `0x1869818`, descriptor slot
  `0x1D08E70`, manager global `0x1E1C5F4`, accessor `0x58E048`, creator `0x58DA84`, and the
  item-lot repository loader `0x56A320`, which stores the tables at `this+0x1C` (Chr), `+0x24`
  (Other), **`+0x2C` (SvrEvent)**. The reader of `+0x2C` was not found: a scan produced **885
  candidates, fewer than ten triaged** — a filtered negative, not an absence proof.
- Whether selector byte `0x24` is literally a component-type enum. Its uniqueness is fact; its
  meaning is inference.
