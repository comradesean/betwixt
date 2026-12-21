# Remaining features

> A per-opcode catalogue of everything still unimplemented, grouped by category with short
> summaries, is in **`tasks/remaining-opcodes.md`**. This file is the prioritised plan; that one
> is the reference.

Derived from `docs/protocol-map-ps3.md` (decompilation-derived, authoritative for BLUS41045)
cross-referenced against the reference checkout, and against what `internal/server/game/boot.go` actually
dispatches.

**66 opcodes are dispatched, plus the push blocks we emit.** Everything below is present in the
retail client and currently unanswered. An unanswered request/response opcode is not harmless:
the client retries silently and **will not open other online UI while one is outstanding**,
which is how several "broken menu" symptoms were eventually explained.

Ordering below is roughly by value-for-effort.

---

## 1. ~~Connection keepalive and bandwidth~~ — DONE (2026-08-05)

| Opcode | Message | Kind |
|---|---|---|
| `0x038D` | `ServerPing` | R/R |
| `0x038E` | `RequestMeasureUploadBandwidth` | R/R |
| `0x038F` | `RequestMeasureDownloadBandwidth` | R/R |
| `0x03B7` | `RequestBenchmarkThroughput` | R/R |

Implemented in `internal/server/game/connection.go`. **The PC reference does not implement any of
these for DS2**, so there was nothing to copy — but all eight messages involved (request and response)
are defined with no fields at all, so an empty reply is the complete answer rather than a stub.

An unanswered `ServerPing` remains a plausible cause of the periodic disconnects that have never
been investigated; now that it is answered, that hypothesis is testable by simply leaving a
client connected.

## 2. ~~Telemetry notifies~~ — DONE (2026-08-05)

All fire-and-forget (`M`): no reply, but they must be registered in the opcode registry with `silent` set or they
pollute the "no handler" log that is our main discovery signal.

| Opcode | Message |
|---|---|
| `0x03E8` / `0x03E9` | `RequestNotifyJoinGuestPlayer` / `LeaveGuestPlayer` |
| `0x03EA` / `0x03EB` | `RequestNotifyJoinSession` / `LeaveSession` |
| `0x03EE` | `RequestNotifyRingBell` |
| `0x03F6` | `RequestNotifyKillEnemy` |
| `0x03F7` | `RequestNotifyBuyItem` |
| `0x03F9` | `RequestNotifyDisconnectSession` |

Implemented in `internal/server/game/telemetry.go`. `RequestNotifyKillEnemy` and
`RequestNotifyBuyItem` feed the `counters` table alongside the death counter, reusing its clamp on
client-supplied counts.

**`RequestNotifyRingBell` (`0x03EE`) is NOT the event-chest trigger** — that hypothesis is dead.
DS2 has exactly two bells (Belfry Luna, Belfry Sol) and each is a lever that opens a gate.
Ringing does not trigger or affect Bell Keeper invasions, which fire on the host's presence in the
belfry, and the Majula mansion has no bell at all. DS2 dropped DS1's persistent bell-flag model.
It is almost certainly plain telemetry, in the same family as `NotifyKillEnemy`/`NotifyBuyItem`.
See `docs/features.md`.

## 3. ~~Player characters + persistence~~ — DONE (2026-08-05)

| Opcode | Message | Kind |
|---|---|---|
| `0x03A9` | `RequestGetPlayerCharacter` | R/R |
| `0x03B5` | `RequestGetPlayerCharacterList` | R/R |

Players and characters are now persisted, and **player ids are stable per PSN account** across
restarts. That retires the id-reuse hazard for players: ids are `AUTOINCREMENT` from 100000, so
they are never reused even after deletes, and the same account always resolves to the same id.

`character_id` is the **client's local slot number**, not a global id — every player has a
character 1 — so characters are keyed `(player_id, character_id)`. Finding that also fixed a live
bug in the leaderboard, which had been keyed on `character_id` alone and would have merged every
player's first character into one board entry.

Slot allocation now consults the store as well as the ids the client volunteers: the client only
knows its own local slots, so allocating from that alone could hand back an id already recorded
for this player and silently merge two characters.

`RequestGetPlayerCharacterList`'s response message has no fields at all, so an empty reply is the
complete answer. Its request shape reads more like an update than a query and is logged in full
pending a capture.

## 4. ~~Visitors~~ — DONE and CONFIRMED LIVE (2026-08-05)

| Opcode | Message |
|---|---|
| `0x03D5` | `RequestGetVisitorList` |
| `0x03D6` | `RequestVisit` |
| `0x03D7` | `RequestRejectVisit` |
| `0x03C9`–`0x03D1` | Visitor push block (9 aliases, unassigned) |

Implemented in `internal/server/game/visitor.go` — the covenant auto-summon systems (Bell
Keepers, Rat King, Blue Sentinels). Structurally the invasion flow, not the sign flow: nothing is
stored, the server brokers between two live sessions and steps out.

**ALL THREE COVENANTS NOW CONFIRMED LIVE (Blue Sentinels, 2026-08-06).** A Sentinel was summoned
into an invaded player's world, defeated the invader, and everyone was returned home — the complete
loop. Session kind **11**.

Two things that had been guesses are now verified by it: covenant id **2 = Blue Sentinels**, watched
changing `6 -> 2` on the wire as the player switched; and the rule that a covenant seal must be
EQUIPPED, not merely joined. The Sentinel sat unsummonable with `skipped_wrong_pool` until the
Guardian's Seal went on, exactly as the Bell Keeper's Seal behaves.

**Push ids confirmed live for two of three covenants.** A Bell Keeper summon pushed `0x03CC`,
exactly `0x3C9 + 3*mode + role` for mode 1 role 0, and the host received it and joined; the
rejection path was exercised too (`0x03CD`). On 2026-08-05 the **Rat King** covenant was confirmed
end-to-end as well — `0x03CF` (mode 2, visit) produced a completed session, and `0x03D0` renders
the client's "summoning failed" text. Only Blue Sentinels (`0x03C9`/`0x03CA`) remains untested.

**The Rat King flow inverts the Bell Keeper one.** The covenant member is the HOST, and the victim
is pulled into *their* world as a grey phantom — the opposite of Bell Keepers, where the covenant
member travels. In both cases the covenant member is the one who sends `RequestVisit`, and the
client works out who actually travels from `type`, so the same push shape serves both. Session
kind is 15 for rat prey.

**The two SIDES ask for different things, and mixing them up caused a real bug.** For a Bell Keeper
summon the **trespasser** — the player standing in the belfry, the one about to be invaded — is the
one who sends `RequestGetVisitorList`, on entering the zone. The **defender** never asks; they are
the answer, offered from the pool. `RequestVisit` then goes the other way, from the covenant member.
So get-list and visit are asked by opposite sides, and generalising from one to the other is wrong.

`bellKeeperCells` used to gate that list request on the trespasser's cell being in a hand-mapped
list. **It no longer gates anything** (2026-08-07): the client only asks on entering a belfry, so it
has already gated on position with the game's own map data, and our list could only ever be a subset
that subtracts. It was missing two cells present in FromSoftware's own captures, so players standing
there were answered with an empty list and never invaded. It is a warning now — an unmapped cell
logs the id to add and the request is served. Do not restore the gate.

**`reason=2` on a rejection is normal, not an error.** It is client-authored and means the target
is not currently invadable; resting at a bonfire is one such state. Proven twice: an identical
request refused at 18:20:44 was accepted at 18:21:05, and a rat summon refused 15 times while the
target sat at a bonfire succeeded within one poll of them walking away.

**The covenant auto-summon is a client poll on a fixed ~20.5s timer.** It re-asks for as long as
the crest is equipped, so an ineligible target used to be re-offered indefinitely — the player saw
"summoning failed" every twenty seconds. Fixed by matchmaking filters, below.

## 4b. Matchmaking filters — DONE and CONFIRMED LIVE (2026-08-05)

**Confirmed at BOTH rat zones** — Grave of Saints and Doors of Pharros. With filtering on, the
target list flipped from `returned=0 skipped_wrong_pool=1` to `returned=1` in the same poll that
the prey entered the summonable zone, and the summon went straight to a joined session on the first
attempt. **Zero rejections since the fix**, against 54 of 55 before it — the clearest evidence that
we had been offering targets that were always going to refuse.

Activity-area cells, both captured on the wire rather than guessed:

| Zone | Activity cell | Map |
|---|---|---|
| Doors of Pharros | `103320` | m10_33 |
| Grave of Saints | `103410` | m10_34 |

**The reference server's label for `103410` is wrong** — it carries only that one constant and
calls it Doors of Pharros. The value was right, so nothing broke, but the name would have sent a
search into the wrong zone. Third confirmed place the reference is wrong for PS3.

Covenant ids **5 (Rat King)** and **6 (Bell Keepers)** are likewise confirmed, read off live status
blobs for players known to be in them.

> **Superseded 2026-08-06: all ten ids, 0-9, are confirmed on the wire.** Each was read from a live
> status blob for a player known to be in that covenant, or watched changing as they switched, and
> several are corroborated by their own content working in the same session. `matchmaking.go` is
> authoritative. The one soft spot is Brotherhood of Blood (3): the id was observed, but its content
> -- Undead Purgatory duels -- has only been tested by players outside it.

Two behaviours worth recording, both CLIENT-side and neither ours to tune:

- The auto-summon poll runs at ~20s, but backs off **4½–6 minutes after a summon that becomes a
  session** (366s and 276s observed). A summon the prey *escapes* costs nothing: polling resumes at
  the normal 20s. Plausibly anti-farm behaviour.
- Escaping into a safe spot genuinely prevents the summon, and is cheap to do.


`internal/server/game/matchmaking.go`. Target lists are no longer "every online player".

The data was arriving all along: the `AllStatus` blob on the status heartbeat (`0x03B8`) is
**ordinary protobuf, not an opaque payload** — it was simply never parsed. It carries soul memory,
covenant, the equipped covenant seals, and `online_activity_area_id`.

**`online_activity_area_id` is the field that matters.** It is 0 whenever the player is not
somewhere the game hosts sessions — resting at a bonfire is the case we hit — and becomes the cell
id when they are. That single field explains the rat summon that failed 15 consecutive times and
then succeeded with no server change: the target was at a bonfire, then walked into the trap zone.

**The visitor "pool" is a property of the target, and the Rat King one is inverted.** You are
rat-summonable precisely because you are *not* a rat, which the in-game text states outright.
Getting this backwards would break the mode entirely, so it is pinned by test.

**The client sends PARTIAL status updates** — an occasional full blob (~1336 bytes) and a stream of
28–52 byte deltas. The profile must therefore be *merged per field*, using proto2 presence, not
rebuilt per message. The first version rebuilt it, so every delta blanked whatever it did not
mention; players flickered in and out of their pools several times a minute and were never offered
to anyone. It looked exactly like an over-strict filter. Regression test:
`TestPartialStatusDoesNotWipeProfile`.

`MatchingParameter`, which every list request carries and whose fields are all `required`, is used
as a fallback so a player is matchable before their first full status blob arrives.

### Confidence in the numbers

**Patch 1.10 is the Scholar of the First Sin update** for the original game (Feb 2015, free to
vanilla owners). The vanilla/SOTFS distinction therefore mostly collapses for us — the real axis is
pre-1.10 vs 1.10+, and we are 1.10+. Notably 1.10 removed the NG/NG+ matchmaking divide and added
the Agape Ring.

Windows are measured in tiers either side of the **item user's** band, and select who they may
connect to. The reference server builds its window around the other party, which for invasions
inverts DS2's documented "never invade below your soul memory" rule — we take its constants but not
its argument order.

| Piece | Confidence |
|---|---|
| Tier bucket model (not a percentage window) | High — testing explicitly debunked the ±% rumours |
| Tier bands 1–43 | High — every source agrees exactly |
| The 359,999,999 band | Medium — majority reading, no published test, only affects >45M |
| Bell Keeper 1/3, Rat 1/3 | Good, though Rat is flagged as not re-tested after 1.10 |
| Blue Sentinels 5/4 | **Disputed** — sources split 5/4 vs 7/6; untested live |
| Activity-area cell ids | 103410 confirmed on our own wire; the second rat cell is unknown |

Apparent unanimity across community sources is misleading: they descend from about **two** lineages
of black-box testing, not five independent ones, and one widely-copied table is a stale snapshot
with every lower bound off by one.

A previous version of this file claimed the Rat window was authoritative because the covenant item
says so in game. It does not — the item text carries no numbers, and the quoted sentence is wiki
boilerplate repeated across unrelated items. The value stands on testing, not on that.

`DSO_MATCHMAKING_FILTERS=0` disables the lot.

### Break-in (invasion) filters

Applied 2026-08-05 after Dark Chasm of Old invasions failed instantly with "unable to find a world
to invade". The list was returning a target and the **host's client was refusing it in ~116ms**;
we relayed that refusal, and the invader read it as nobody being found.

**CONFIRMED LIVE** after the fix: `returned=1` with all three skip counters at zero, push `0x03BD`,
guest joined, session kind **7**. The client queried cell `400330` — the chasm the invader was
standing in — which also disproves an earlier guess here that the client only shops the two chasms
it is *not* in. It queries all three; we had merely sampled two.

**The cause is invadability, not location.** A player cannot be broken into while resting at a
bonfire, while their activity area is 0, or **after burning a Human Effigy** — DS2's deliberate
opt-out of invasion, which we had been ignoring entirely. Symptom to remember: the invasion becomes
possible the moment the host's state changes, with nothing changing server-side.

**RESOLVED: we were telling the host the wrong location.** The push echoed the *invader's* requested
`cell_id`, so a host standing in `400330` was told it was being invaded in `400310`. It compared
that against where it actually was, disagreed, and refused in ~100ms — read by the invader as
"unable to find a world to invade". The push now carries the **host's** area and cell, since the
invader travels to the host.

**DONE — Dark Chasm of Old invasions are fully working and signed off (2026-08-05).**

**CONFIRMED LIVE across the full matrix: 7 invasions, 7 joins, 0 rejections.** All three cells
exercised as both the requested and the pushed value, same-cell and cross-cell:

| requested | pushed | result |
|---|---|---|
| `400320` | `400330` | joined |
| `400310` | `400310` | joined |
| `400330` | `400320` | joined |
| `400320` | `400320` | joined |

One orb reaching a host in a different chasm is the documented behaviour and had never worked
before. Join latency is a near-constant ~14.5s (14.1 / 14.6 / 14.7 observed), so it is a fixed
client-side handshake rather than anything load-dependent.

No transport warnings during any of it, which also exercises the send pacing — these sessions carry
the large ghost-list replies that killed a session before the fix.

**A cell FILTER was added twice and was wrong both times.** It hid the symptom by only ever
offering same-cell hosts, but each orb use is a single query for a single cell and the client does
not keep searching within a use — so a miss burned the attempt and the player retried until the
assigned cell happened to match. That directly contradicts "a Cracked Red Eye Orb can invade any of
the three Chasms regardless of which one you're in".

The client does cycle cells across attempts, and its own cell is in the rotation — verified with
both players at `400330`, where the invader queried `400310`, `400310`, then `400330`. An earlier
note claiming the client "excludes the chasm it is standing in" was invented from a four-query
sample and is wrong.

The list logs `available_cells` beside the queried `cell_id`, and the push logs `requested_cell`
and `pushed_cell` side by side — so if a host ever refuses while those two differ, the cell echo
was not the cause and this whole explanation needs revisiting.

**An empty list produces an instant in-game failure, and that is the CLIENT.** When `returned=0`
the client never sends `RequestBreakInTarget` at all; it prints "unable to find a world to invade"
by itself. We answer list requests in 1–2ms and have no way to make it wait. Any "searching…"
period would have to be the client's, and this one does not have it for an empty list.

Worth recording as a process note: the invadability gate and the location rule shipped together,
and the improvement was initially credited to the wrong one. Two filters in one deploy cannot be
told apart by a single test.

**OPEN: at least one invadability gate is still unmodelled, and it could not be reproduced.**
At 21:29:04 the host's client refused an invasion while every check we have passed
(`skipped_not_invadable=0`, not at a bonfire, no burnt effigy, activity area non-zero). Walking out
of a particular spot made it work. Field-level status logging was added specifically to catch this,
but by the time it was deployed the behaviour had stopped happening and repeated attempts could not
bring it back — so we have no capture of the failing state and **no identified cause**.

The logging stays in place and is silent until something moves, so a recurrence will be recorded
without anyone having to remember this. If it does recur, the field that flips as invasion becomes
possible is the answer.

Candidates never ruled out: an area transition or fog gate, a post-session cooldown on the host, or
a purely positional rule the client derives from geometry the server never sees. The last would
explain the failure to reproduce and would mean there is nothing for us to model.

**`PlayerLocation.cell_id` is NOT the `cell_id` in matchmaking requests.** It is a large opaque id
(`37749729` observed) in a different space from the 6-digit `online_activity_area_id` (`400330`)
that matching uses. Reading the wrong one would silently match nobody.

Soul memory uses **0 tiers below, 4 above** — invaders reach up, never down. DS2's anti-twink rule,
and the best-evidenced figure in the system, since the Cracked Red Eye Orb was the probe used to
derive the tier table.

**Still not applied to sign lists or quick match** — deliberately. Those work today, their ranges
are less certain, and a wrong filter there would break confirmed features.

Historical note on how they were chosen: Nine aliases across `0x03C9`-`0x03D1` for three message
types. We send `0x03CF`/`0x03D0`/`0x03D1`, which is better supported than a guess: the PC protos
assign exactly those to exactly those types, and unlike the BreakIn pushes (PC says
`0x03FB`-`0x03FD`, absent from this binary) the decompilation confirms all three exist here.
Three consecutive values hitting three different types also fits interleaved aliasing, which is
documented for the QuickMatch block.

**If a visit silently does nothing in-game, flip to `0x03C9`/`0x03CC`/`0x03CF`** — the first
alias of each contiguous group, the shape that proved right for BreakIn.

**`PushRequestRemoveVisitor` is deliberately not sent.** Telling a host their visitor left needs
to know which host a departing player was in, and no visit session is tracked. The phantom clears
on the clients' own timeout instead — the natural companion to the visit-session concept
QuickMatch will need anyway.

## 5. ~~Quick match~~ — DONE (2026-08-05)

| Opcode | Message |
|---|---|
| `0x03D9`–`0x03DE` | Register / Unregister / Update / Search / Join / Reject |
| `0x03E0`–`0x03E7` | QuickMatch push block (8 aliases, unassigned) |

Implemented in `internal/server/game/quickmatch.go`. DS2's 1v1 duelling arenas — "Undead Match"
is DS3 terminology and does not apply. `QuickMatchGameMode` names a **venue**, not a format: Blue
(0) is the Cathedral of Blue, Brotherhood (1) is Undead Purgatory.

Unlike every other mode this one is *advertised* rather than brokered, so it keeps state: a player
registers and stays registered until they withdraw or disconnect. Filtering is by area, cell and
mode, which is the whole filter — Soul Memory is ignored in arenas.

Push ids are much better evidenced than the Visitor block: the PC enum's four values
(`0x03E1`/`0x03E3`/`0x03E5`/`0x03E7`) are **all odd**, and the decompilation records the odds as a
complete registration pass. `PushRequestAllowQuickMatch` is deliberately never sent — acceptance
is built by the host's client and tunnelled through the `0x0320` relay, as with invasions.

**Confirmed live** — a full duel completed at Undead Purgatory, push id `0x03E1`, no transport
stalls.

**The three statues are handled.** Each arena has three statues by the bonfire, each a vote for a
different map: on the Brotherhood side a long bridge over a lethal drop, a two-level labyrinth,
and a large circular scaffolded stage. You are matched at your own map when someone is queued
there and paired across maps when nobody is, with the higher covenant rank deciding which map is
used. Matching therefore orders by cell rather than filtering on it — a strict filter left two
players at different statues visible to each other and never able to meet.

**Settled: `cell_id` does NOT carry the statue.** The left and middle statues at Undead Purgatory
both register `cell_id=102350`, so the cell is fixed per venue and the map choice rides elsewhere
— almost certainly inside the opaque `MatchingParameter`. Map selection works correctly in game
regardless, so whatever channel carries it does not involve us. The cross-map ordering is
therefore a no-op in practice, kept because it costs nothing and is right if the map ever does
reach us.

**Rough edge worth watching:** if both players register and neither searches, both sit advertising
and no match forms — seen live as a ~23-second stall that broke as soon as one player re-queued.
The server is passive by design here. Whether the real server actively paired two waiting
registrations is unknown.

**Not implemented:** the higher-ranked player's map choice deciding the venue. Covenant rank is
not tracked, and map selection is most likely negotiated client-to-client after the join.

## 6. ~~Mirror Knight~~ — DONE (2026-08-05)

| Opcode | Message |
|---|---|
| `0x039E`–`0x03A4` | Create / Update / Remove / GetList / Summon / Reject |
| `0x03A5`–`0x03A7` | Summon / Reject / Remove pushes |
| `0x03D8` | `RequestNotifyMirrorKnight` (M) |

The Looking Glass Knight in King's Passage, Drangleic Castle — NOT Belfry Sol. The summoned
player is hostile and fights for the boss, volunteering via a Red Sign Soapstone sign left
anywhere in the castle, which is why the create message carries no area or cell.

Implemented in `internal/server/game/mirrorknight.go`. Reuses `signStore` with a **disjoint id
range** (`firstMirrorKnightSignID = 500000`) — both stores seed independently, so sharing the
range would hand an arena sign and a summon sign the same id, and the client caches by sign id
without distinguishing the two systems.

The structural difference from ordinary signs: **no placement**. `RequestCreateMirrorKnightSign`
carries no area or cell, so listing cannot filter by position. `SignData` still requires
`online_area_id`, `cell_id` and `sign_type`, so those go out as zero — absent required fields
would be rejected outright.

Not yet confirmed in-game: needs two clients at Drangleic Castle's King's Passage.

## 7. ~~Power stone ranking~~ — DONE (2026-08-05)

| Opcode | Message |
|---|---|
| `0x03F3` | `RequestRegisterPowerStoneData` |
| `0x03F4` | `RequestGetPowerStoneRanking` |
| `0x03F5` | `RequestGetPowerStoneMyRanking` |
| `0x03F8` | `RequestGetPowerStoneRankingRecordCount` |

Implemented in `internal/server/game/ranking.go`, persisted in `power_stone_rankings`.

Ranks are **derived on read** rather than stored, so they cannot go stale against the scores they
describe — the reference keeps them as columns and has to maintain them. `serial_rank` is a
unique 1-based position; `rank` is a competition rank where ties share a value.

The client's `offset` is **1-based**, matching the reference. The submission carries an
*increment*, not a total, and is bounded — the board is persistent, so an unvalidated increment
would let one modified client pin the top of it permanently.

**Keyed by `character_id`, which the protocol dictates** (`RequestGetPowerStoneMyRanking` looks up
by character alone). Since character ids are still per-run and in memory, a reused id would
inherit a previous character's score. That is the id-reuse hazard again, and persisting
characters is the fix.

## 7b. Ghosts — FIXED and CONFIRMED LIVE (2026-08-05)

**Ghosts render in game.** Confirmed by a player immediately after the field-number fix below, on a
feature that had never worked once in the project's history.

Ghosts had never once been seen in game, despite 80 recorded and lists returning up to 8 per
request. The server was storing and returning them correctly the whole time.

**`RequestGetGhostDataListResponse.ghosts` is field 2 on PS3, not field 3.** We took field 3 from
the PC/reference proto. The client's parser (v1.10 `0x1685110`, same shape in v1.00) tests only
fields 1 and 2 and sends everything else to `SkipField`; its serialiser (`0x1634668`) emits
`li r3,2`. So every list we ever sent was discarded in full, silently.

A comment in `ghost.go` asserted the opposite — that field 3 was correct and field 2 "would produce
a message the client silently ignores". Confidently wrong, and it is why this survived so long. The
regression test now asserts on the **wire bytes** rather than through the generated API, since the
Go struct will happily round-trip whatever number the proto declares.

The working `RequestGetBloodMessageListResponse` has the identical `{1 uint32, 2 repeated}` shape,
which is exactly why blood messages rendered and ghosts did not.

`online_area_id` is `required` and not decorative: the client stamps it into every ghost record it
builds from the reply.

## 7c. Bloodstains — FIXED and CONFIRMED LIVE (2026-08-06)

**The cause was the id floor.** Bloodstain ids started at 1; every other store (signs, ghosts,
Mirror Knight) deliberately starts at 100000 because the client caches state by server-assigned id
and small ids collide with sentinels or stale entries. Bloodstains were the one store that never
got that treatment. Raising the floor made them appear.

Evidence it is the id and not something else: same two players, same area, same cross-player
selection, and a blob byte-identical to the one that had been failing — the only variable that
changed is `bloodstain_id`, `1..6` before and `100000` after. Not formally A/B tested, so call it
strongly indicated rather than proven.

**Stains are also interactive.** `0x0393 RequestGetDeadingGhost` has now fired for the first time in
the project's history — it had been zero in every prior session — which is the client fetching the
~1.5 KB death replay when a player touches a stain. That exercises the whole feature, not just the
marker.

**The client's validator was innocent.** The decompilation found a byte-exact gate at v1.10
`0x695D2C` — buffer non-null, length exactly 16, leading u32 equal to `0x0039000B` — and bloodstains
are the only ground feature that *drops* an entry when it fails, silently. Live logging shows our
blob is `0039000b000186a5f2a1015cfa52e500`: correct stamp, correct length, and identical between
storage and the wire. The agent that found the gate explicitly declined to claim it was firing, and
was right not to.

### Historical: what was ruled out on the way

The same investigation **cleared** the bloodstain wire shapes. `RequestGetBloodstainListResponse`
really does carry only `repeated BloodstainInfo = 1` with no area echo — confirmed three ways in
both builds — and `BloodstainInfo` is exactly `{1 area, 2 cell, 3 id, 4 data}` as we send it. The
asymmetry with every other list response is real and intentional, not a proto error.

So the earlier suspicion recorded here, that a missing area echo was to blame, is **wrong**.

Also ruled out from the binary: there is no count cap, cell filter, distance check or `data`
predicate in the client's network layer. The `0x0392` poll wrapper copies every returned element
into its output vector, using the same plumbing as the blood-message path.

**Ghosts now working NARROWS this considerably.** Both features share the recording pipeline, the
`inCells` selection, the per-cell request shape and the same client-side network plumbing — and
ghosts render while stains do not. So the cause is bloodstain-specific, not anything shared.

Where the client drops them is **above the network API**, reached only through an interface vtable
with no direct callers, and was not traced. Two facts worth carrying:

- The client has **never** sent `0x0393 RequestGetDeadingGhost` in any logged session, so it never
  had a stain object to touch. The loss is at or before stain creation, not at replay fetch.
- All four `BloodstainInfo` fields are `required` and the response's `IsInitialized` walks every
  element, so one element missing one field voids the entire list.

Two defects were fixed on the way, neither proven to be the cause: ids started at 1 where every
other store starts at 100000, and players were being handed back their own death markers.

**Fidelity gap, both features:** `CellLimitData` field 2 is a PER-CELL cap (the client asks for 5
per cell, 40 total). `inCells` ignores it and applies only the global maximum.

## 7d. The belfry bell — WORKING, one open question

Full write-up in **`tasks/bell-broadcast.md`**.

The chain is confirmed end to end: a covenant defender wins a belfry duel, the lever unlocks,
pulling it sends `0x03EE`, and we relay `0x03EF` to other players. The receiving client reads
**none** of the message — it sets a boolean latch, and the script in whatever belfry map is
loaded plays that map's own bell.

**OPEN and not guessable: did FromSoftware's server filter these, and by what predicate?** We
currently send only to players in the ringing bell's map. That is inference — the client cannot
distinguish bells, so the server is the only place the decision can be made — and inference of
exactly the kind that has been wrong repeatedly here. The discriminating question is whether any
retail player ever heard a belfry bell while nowhere near a belfry.

## 8. Pushes we never send

| Opcode | Message | Note |
|---|---|---|
| `0x038B` | `RegulationFileUpdatePushMessage` | **DONE, and it drives two features.** Replaces one whole resource file in the running client on the next frame, no restart. Confirmed live on both routes: params (the Majula event chest paid out) and FMG (the obelisk displays what we send). `internal/server/game/regulationpush.go`; see `tasks/regulation-push-038b.md`. |
| `0x038C` | `PlayerInfoUploadConfigPushMessage` | **RULED OUT as a chest trigger, do not implement.** Upload scheduling only — the handler applies lower bounds to three periods and has no field able to carry an item, a file or a flag. See `tasks/majula-event-chest.md`. |
| `0x03EF` | `PushRequestNotifyRingBell` | **Not** the session-disconnect push it was long assumed to be — name read off `GetTypeName`. A server→client bell broadcast the client already has a handler for. See below. |

---

## Known-unknowns worth keeping in view

- **Four opcodes are unidentified**: `0x0387`, `0x0388`, `0x038A`, `0x0390` (the last is
  NRLogging-related). None have been observed live.
- **`pushBreakInRejected` is unverified** — it assumes the alias immediately after
  `breakInPushID`. A *declined* invasion may not notify the invader. Cheap to test.
- **Auto-summon range probably includes PHYSICAL distance, and we ignore it.** Believed real from
  play (2026-08-07); neither the threshold nor the mechanism is known. It is recorded rather than
  dismissed because the data is on the wire and we discard it: `PlayerLocation.position` is a
  Vector of three floats in every status heartbeat, and `applyStatus` reads only the two area ids
  from that message. Either FromSoftware filtered on it — uploading coordinates to a matchmaking
  server every heartbeat otherwise buys nothing — or it is transport for a summoned phantom's
  spawn point, since the same blob is handed to the other client. Nothing here distinguishes the
  two. The cheap test is two eligible players in one activity area, far apart: if the summon finds
  nobody, distance is real.
- **Region matching is not implemented, and cannot be done from the protocol alone.** There is **no
  region identifier anywhere in the message set** — every `region` hit across all protos is the same
  boolean preference, `disable_cross_region_play`, carried in both `PlayerStatus` (field 9) and
  `MatchingParameter` (field 8). Nothing tells a client what region anyone else is in, so the client
  cannot filter or display it and **the server is the only place region can be decided** — from the
  source IP or the account, neither of which the protocol carries.

  We parse `disable_cross_region_play` into `matchProfile`, log it, and **never use it in a filter**,
  so no list we return has ever considered region. That is the whole explanation for invasions
  ignoring region; it does not need the other player to have set anything.

  Two things to settle before implementing, both cheap and both capable of silently inverting the
  filter if guessed:
  - ~~**Polarity of field 8.**~~ **ANSWERED 2026-08-08.** The player toggled the in-game option, so
    the corpus now holds both values, and peer IPs give the host's country for every invasion.
    **With field 8 = 1 we were matched into 14 countries** (FR, CN, IT, RU, JP, DE, PL, UA, SE, DZ,
    AT, BR, TR, GB) across 54 invasions, against 15 US ones — so `1` is NOT a restriction that
    FromSoftware honoured, whichever way the name is meant to read. The `0` sample is six invasions
    and settles nothing by itself. See `tasks/bell-broadcast.md`.
  - **Whether `unknown_9` is the region.** Also `1` everywhere — but every capture is from one
    location, so constant-ness proves nothing. A capture from a second location settles it.

  Implementation would need IP→region from outside the protocol: same-/24 or same-ASN grouping (no
  data files, useless internationally), a hand-kept table in config, or a GeoIP database.

- **The covenant icon does not glow everywhere.** Also from play: there are a few places it stays
  dark and the client decides which. Likely already modelled — `online_activity_area_id` is 0
  wherever the game does not host sessions, and `visitorPoolFor` returns None on that — so the
  test is whether a dark spot reports a non-zero activity area. If it does, something else is
  deciding and we do not know what.
- **Five opcodes must never be implemented**: `0x03FB`–`0x03FD`, `0x03FF`, `0x0400` are in the
  PC/SOTFS map but have no code at all in the v1.00 binary. See the warning at the top of
  `docs/protocol-map-ps3.md`. (`0x03FA` exists in v1.10 and is implemented as area matching —
  see the correction note in that file.)
