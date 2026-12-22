# Catalogue of unimplemented opcodes

Computed from `docs/protocol-map-ps3.md` (decompilation-derived, authoritative for BLUS41045)
against what `internal/server/game/` actually dispatches or sends. Not from the PC map, and not
from the reference checkout — both describe messages this client does not contain.

**66 opcodes are dispatched, plus the push blocks the server emits** (`0x0389`, `0x038B`, `0x03AA`, `0x03EF`,
and the BreakIn / Visitor / QuickMatch alias blocks based at `0x03B9`, `0x03C9`, `0x03E0`).

> **Checked against the code 2026-08-07.** Quick match is implemented and duelled live; `0x03EF`
> is the belfry bell and is implemented; `0x03FA` is implemented and is off the never-implement list.

A note on counting: three subsystems register many more push opcodes than they have message
types (BreakIn 16 for 4, Visitor 9 for 3, QuickMatch 8 for 4). Those extra values are *aliases of
message types already handled*, not separate features, so they are catalogued separately from
real gaps.

---

## A. Real features not built — none

Every named multiplayer mode has an implementation:

- **A1. Quick match.** `internal/server/game/quickmatch.go` handles all six of
  `0x03D9`–`0x03DE`, and **a full duel completed live at Undead Purgatory**. The push block is
  `quickMatchPushBase + 2*role + (1 - mode)` — mode-minor *and* inverted, which is the detail that
  makes it unlike the other two blocks.
- **A2. Power-stone ranking.** `ranking.go`, persisted in
  `power_stone_rankings`. Ranks derived on read; `offset` is 1-based; submissions are increments and
  are bounded.
- **A3. Player-character reads + persistence.** Player ids are stable per PSN
  account across restarts; characters are keyed `(player_id, character_id)` because `character_id`
  is the client's local slot number.

  Note the PC map is wrong here: it puts `RequestGetPlayerCharacterList` at `0x03A1`, which on PS3
  is `RequestGetMirrorKnightSignList`.

  On PS3 `RequestGetPlayerCharacterList` is `0x03B5`. The server answers it since commit 487a1ea (it echoes the requested ids and returns the stored character data, or an empty blob). What makes the client send it is unknown: no PS3 client sent it in the 2026-12-21 session, and opening Player Info from the Champion's Tablet does not send it. The remaining candidate is inspecting another player's sign or phantom, which needs two clients.

---

## B. Pushes the server never sends — 1 opcode

| Opcode | Message | Summary |
|---|---|---|
| `0x038C` | `PlayerInfoUploadConfigPushMessage` | **Deliberately not implemented as a feature** — upload scheduling only. Handler `0x15F4580` parses, applies lower bounds (`upload_period >= 5`, `char_data >= 60`, `enemy_kill >= 5`) and makes one virtual call; no field can carry an item, a file or a flag, which is what ruled it out as the event-chest trigger. FromSoftware genuinely sent it, carrying an element-id list. **But see §C — it is the best candidate for what switches the four unidentified opcodes on, and sending it as a probe is a different act from implementing it.** |

The server does send these two pushes:

- `0x038B` `RegulationFileUpdatePushMessage` drives two features. It replaces one
  whole resource file in the running client on the next frame, no restart. Confirmed live on both
  routes: params (the Majula event chest paid out) and FMG (the Majula obelisk displays the pushed
  text). `regulationpush.go`; full trace in `tasks/regulation-push-038b.md`.
- `0x03EF` is `PushRequestNotifyRingBell`, the belfry bell broadcast, not a session-disconnect
  push. Confirmed live: a player outside the belfry and not in the session heard the bell. `bell.go`. See `tasks/bell-broadcast.md`.

---

## C. Unidentified — 4 opcodes

`0x0387`, `0x0388`, `0x038A`, `0x0390`. Present in the binary, no message type recovered, and never
observed from a real client.

**They are client→server, not pushes** (established 2026-08-07). Each has a *send site* rather than
a push-handler registration, which is the discriminator — compare `0x0389`/`0x038B`/`0x038C`, which
have dispatcher→handler entries and are marked `P`:

| Opcode | Send site | Note |
|---|---|---|
| `0x0387` | `0x16638F4` | ┐ |
| `0x0388` | `0x1663994` | ├ all three from **one** function, `0x16633A8`, via `bl 0x1798AA0` |
| `0x038A` | `0x1663A34` | ┘ |
| `0x0390` | `0x166806C` | fn `0x1667770`, builds `NRLoggingMessage` |

So the server would *answer* these, never send them.

**The PC capture corpus cannot help, and its silence is not evidence.** These four are **new on
PS3** — absent from the reference's DS2 *and* DS3 tables — and the corpus is from the PC/Steam
client. The platform split is visible in the corpus listing itself, which contains `0x03FF` and
`0x0400`, two opcodes that do not exist in the PS3 binary at all.

**They would appear in the server's own log**, as `game: no handler, not replying`. That line has
never fired for them across many PS3 logins, so the client is genuinely not sending them — they are
conditional on something the server does not do.

**Best candidate: `0x038C` schedules them.** It carries exactly **three** periods
(`upload_period`, `char_data_upload_period`, `enemy_kill_upload_period`), and `0x0387`/`0x0388`/
`0x038A` are exactly **three** opcodes emitted from a single dispatch function; `0x0390` is
separately the `NRLoggingMessage` uploader. That reads like scheduled telemetry that stays off until
a server schedules it. Against the hypothesis: FromSoftware *did* send `0x038C` in the captured PC
sessions and nothing followed — but on a platform where these opcodes do not exist, so it neither
confirms nor refutes.

**The experiment** is cheap and PS3-native: send `0x038C` once with short periods and watch for
`no handler` lines in this range. Until then "wait for a capture" is circular — nothing can appear
in a PS3 capture that the client has no reason to send.

---

## D. Push aliases

All 33 aliases are mapped. They are **not** several aliases per message type: each manager is
instantiated once per gameplay MODE, and every instance registers all of its message types at its
own slice of the block. A shared callback re-derives the role from `opcode - block_base` with a
bitmask. So an alias identifies a **(mode, role) pair**.

| Block | Formula | Roles |
|---|---|---|
| BreakIn `0x03B9`–`0x03C8` | `0x3B9 + 4*mode + role` | 0 target, 1 reject, 2 allow, 3 **dead — no handler** |
| Visitor `0x03C9`–`0x03D1` | `0x3C9 + 3*mode + role` | 0 visit, 1 reject, 2 remove |
| QuickMatch `0x03E0`–`0x03E7` | `0x3E0 + 2*role + (1 - mode)` (mode-MINOR and INVERTED) | 0 join, 1 reject, 2 allow, 3 remove |

mode is the request's own type enum: `BreakInType`, `VisitorType`, `QuickMatchGameMode`.

Verified identical in v1.00 and v1.10 — same masks, same jump table, only relocated. Corroborated
from the send side: the invader's `0x0320` Allow-relay picks `0x3BB`/`0x3BF`/`0x3C3`/`0x3C7` by
mode, exactly the role-2 set, derived by a different route.

**There is no working Remove push for BreakIn.** `PushRequestRemoveBreakInTarget` is linked in but
the manager never loads its vtable and the callback has no role-3 branch, so it is silently
discarded on all sixteen ids.

**Earlier misreading:** `0x3BD`, `0x3C1` and `0x3C5` were each tested live as rejections and ignored,
because they are TARGET pushes for modes 1/2/3. The original `breakInPushID + 1` = `0x3BA` was
right all along for mode 0, and the invader's client acts on it (§F item 1).

---

## E. Never implement — 5 opcodes

`0x03FB`, `0x03FC`, `0x03FD`, `0x03FF`, `0x0400`.

Listed as DS2 opcodes by the PC/SOTFS map, so anyone working from that map implements them by
default. **This client contains no code for any of them**, and a server that sends `0x03FB` will
simply never be dispatched.

**`0x03FA` was on this list and came off it.** It exists only in **v1.10** — `li r4,0x03fa` occurs
zero times in the v1.00 binary and twice in the title update — and two v1.10 machines were seen
sending it at boot with a 29-byte payload that decoded cleanly. It is now deliberately implemented
as `RequestGetRightMatchingArea` in `matchingarea.go`. The lesson is in `versions.go`: an
"absent from the binary" result is only ever true *of the build it was measured on*.

`internal/server/game/opcodes_test.go` fails the build if any of the five is ever dispatched, and
also asserts every dispatched opcode appears as present in the PS3 map.

---

## F. What is actually left

Not opcodes to build — live tests and open questions.

1. **A declined invasion.** `pushBreakInRejected` sends the alias immediately after `breakInPushID`, i.e. `0x3BA` for mode 0, and the invader's client acts on it. Test (2026-12-21, one client, `DSO_DEBUG_FORCE_BREAKIN_REJECT=1`, Cracked Red Eye Orb in Forest of Fallen Giants): the server listed a synthetic target, the client sent `RequestBreakInTarget` (`0x03D3`), the server pushed `0x03BA`, and "Unable to find a world to invade" appeared immediately (list to push in 66 ms). Control with `DSO_BREAKIN_REJECT_PUSH_ID=956` (`0x03BC`): the client kept "Searching for world to invade" for more than 22 s and showed the same message only at its own timeout. `DSO_BREAKIN_REJECT_PUSH_ID` is parsed base 10 only (`envUint`); a hex value falls back to the default. Remaining: whether a real host's client sends `RequestRejectBreakInTarget` (`0x03D4`) when it declines; needs two clients.
2. **The chest and the obelisk landing in one login.** Confirmed 2026-12-21: the three login pushes (`regulation.fmg` at 0 s, `ItemLotParam2_SvrEvent.param` at 2 s, `OnlineEventParam.param` at 4 s) all applied in the same login, in four logins. The 2 s gap is sufficient.
3. **`0x038C` as a probe for §C.**
4. **`PushRequestRemoveVisitor` (`0x03CB`/`0x03CE`/`0x03D1` by mode) is never sent.** Telling a host their visitor left needs
   to know which host a departing player was in, and no visit session is tracked. The phantom clears
   on the clients' own timeout instead.
5. **Physical distance in auto-summon range**, and **the places the covenant icon does not glow** —
   both believed real from play, both unmeasured. See `tasks/remaining-features.md`.
6. **The bell toll's reach beyond the belfry maps.** A toll does not cross between Belfry Luna and
   Belfry Sol (0 of 6, `tasks/bell-broadcast.md`); the server sends each toll to its own belfry map
   only (`bell.go:313-316`). Unknown: whether FromSoftware also sent it to other maps whose script
   plays a bell, such as Sinner's Rise (`10170000`). A partial walk on 2026-12-21 with an unfiltered test toll heard it in Lost Bastille (area `10160000`) and not in Forest of Fallen Giants (`10100000`), both matching `bellRegions`. Next: derive each belfry's audible areas from the client binary instead of walking.

---

## Confirmed from live PC captures (2026-08-07/08)

`tasks/live-capture-corpus.md` has the full corpus: 25,851 messages in 49 buckets across three
capture batches, with every server response paired to its request by the message index. Relevant
here:

| opcode | finding |
|---|---|
| `0x0320` | **Push wrapper.** Server→client with `msg_index = 0xFFFFFFFF`; the real push id is protobuf field 1. Client→server it really is `RequestSendMessageToPlayers`. |
| `0x038C` | Genuinely sent by FromSoftware, carrying an element-id list. Reading as upload scheduling stands. |
| `0x03AA` | `PushRequestEvaluateBloodMessage` seen live. |
| `0x03CC` | **Bell Keeper visitor push**, 72 instances. Layout matches the server's `PushRequestVisit` field for field. Its area/cell fields are the recipient's own registered area and cell (52 of 52, `tasks/invasion-timeline.md` §1.6); in this corpus those were the belfry cells `101630` (Luna) and `101910` (Sol). |
| `0x03EF` | `PushRequestNotifyRingBell` seen live, 27 instances. See `tasks/bell-broadcast.md`. |
| `0x03EE` | 6 instances, all in batches 2 and 3; none in batch 1, where neither captured client was a host in a belfry. Sent by the host's client after it dies; four have the matching `0x03EF` on the other machine ~95 ms later (`tasks/unknown-fields.md` §1). |
| `0x03FA`, `0x03FF`, `0x0400` | Present in the corpus, which is the PC/PS3 split made visible: `0x03FA` exists on PS3 only from v1.10, and `0x03FF`/`0x0400` not at all. |
