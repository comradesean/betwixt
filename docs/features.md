# What the player sees, and which opcodes make it happen

> **Purpose.** `docs/protocol-map-ps3.md` says what the wire carries. This document says what a
> player at a PS3 is *doing* when that traffic happens, and whether Lands Betwixt Reborn answers.
> It is organised by feature, not by opcode, and marks where the mapping is inference rather
> than fact.
>
> **Target: original Dark Souls II on PS3, BLUS41045.** Not Scholar of the First Sin, not DS1, not
> DS3. Where an edition or patch changed a mechanic and it matters, it is called out.
>
> **Patch 1.10 matters.** The last old-gen patch, **1.10 (5 February 2015)**, shipped to
> PS3/360/DX9-PC and backported several changes commonly called "SotFS changes", including the
> **Agape Ring** and relaxed NG/NG+ matchmaking. `tools/rpcs3/dso.yml` carries patch blocks for
> v1.00 and v1.10, so the target can be either side of that line. "SotFS-only" and "1.10-only"
> are different claims and this document keeps them apart.

## Rules this document follows

1. **The decompilation wins.** Player behaviour comes from the wikis; opcode facts come from
   `docs/protocol-map-ps3.md`. A wiki claim never promotes an opcode guess to a fact.
2. **`docs/protocol-map.md` (PC/SOTFS, reference-derived) is not a source here.** It is wrong for PS3 in
   fourteen places, and five opcodes it lists — `0x03FB`–`0x03FD`, `0x03FF`, `0x0400` — have no code
   at all in this binary. (`0x03FA` also appears in the PC map; on PS3 it exists from v1.10 on —
   see `versions.go` — and is routed.)
3. **Inference is labelled.** Anything marked **INFERRED** is a bridge between a wiki fact and an
   opcode fact that neither source states outright.
4. **Enum member names are PC-derived.** Message *class* names (`RequestCreateSign`) were recovered
   from the PS3 binary's own vtables. Enum *members* (`SignType_SmallWhiteSoapstone`,
   `VisitorType_BellKeepers`) were not — they come from the PC reference protos in
   `proto/DS2_Frpg2RequestMessage.proto`, several carrying "guessing, needs validation" comments from
   their original author. The wire *values* are real, because the client sends them. The *labels* are
   borrowed.

## Status vocabulary

| Term | Means |
|---|---|
| **Working** | Exercised end to end by two real BLUS41045 clients against this server. Evidence in `docs/STATUS.md`. |
| **Implemented, unconfirmed** | Code exists and unit tests pass, but no console has driven it. Usually because an unverified push alias sits in the path. |
| **Not built** | No handler. The client's request goes unanswered. |

An unanswered request/response opcode is **not** harmless: the client silently retries and **does not
open other online UI while one is outstanding**. This explains several "broken menu" symptoms.

---

## 1. Blood messages

**What the player does.** DS2 has **no soapstone item for messages**: writing one is a menu
function available from leaving Things Betwixt onward. The player opens the pause menu, picks the
message icon, and assembles a line from a fixed template plus a word list. **Each character may
have ten messages placed at once**, and can revisit its own to edit or delete one and free a slot.
Other players walking the same ground see the sigil, read it, and rate it. A positive rating gives
the author a **partial health restore wherever the author is**, shown as a small point of light,
scaled by how many ratings that message has accumulated. That reward is why every ledge in
Drangleic carries "try jumping".

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03AB` | `RequestCreateBloodMessage` | R/R |
| `0x03AC` | `RequestRemoveBloodMessage` | R/R |
| `0x03AD` | `RequestReentryBloodMessage` | R/R |
| `0x03AE` | `RequestGetBloodMessageList` | R/R |
| `0x03AF` | `RequestEvaluateBloodMessage` | R/R |
| `0x03B0` | `RequestGetBloodMessageEvaluation` | R/R |
| `0x03AA` | `PushRequestEvaluateBloodMessage` (name inferred in the map) | P |

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/bloodmessage.go`. Placed, listed, rated
cross-client and persisted in SQLite. The praise notification was the **first push ever delivered on
PS3** and is what proved the push transport model.

**Notes**

- The message body is a word-ID blob the server never interprets. Across the whole DS2 schema the
  only genuine free text server→client is `AnnounceMessageData`'s header/message and
  `ManagementTextMessage` — everything else is a PSN id or a template id.
- The health restore is the *client's* reaction to the `0x03AA` push. The server only forwards.
- **The ten-message cap is enforced client-side.** The store has no per-character limit, so a
  modified client could flood the world; the reference has the same hole.
- **Negative ratings do not exist on PS3.** Wiki sources describe DS2 rating as positive *or* negative, but the PS3 rating dialog offers only "Rate" (confirmed in game 2026-12-21). `RequestEvaluateBloodMessage` (`0x03AF`, a 15-byte payload live) carries only `online_area_id`, `cell_id` and `message_id` (`proto/DS2_Frpg2RequestMessage.proto:247-251`) and no sign, and `BloodMessageData` exposes only a `good` counter, so `handleEvaluateBloodMessage` counting every evaluation as praise matches the client (`internal/server/game/bloodmessage.go:134-166`). Rating message 100001 moved its stored rating from 2 to 3.
- `0x03AA`'s message *name* is inferred from the enclosing manager; the *opcode* is certain — a
  directly registered push handler at `0x158ECEC`, not an alias.
- **`RequestGetAreaBloodMessageList` (`0x03FF`) does not exist here.** Area-wide message queries are
  a SOTFS addition. On PS3 there is one listing call and it is cell-scoped.
- Self-rating is declined rather than punished; the reference disconnects for it.
- Message ids start at 100000 and never repeat, because the client caches rating state by id. A
  reused id once made a brand-new message show as already rated.

---

## 2. Bloodstains and death replays

**What the player does.** Dark bloodstains mark where other players died. Touching one plays a few
seconds of their final moments — **only their phantom is shown, not the enemy that killed them**, so
reading a stain is inference, not evidence. No item, no covenant, no toggle: it happens while online.
Placement is deliberately approximate — for a fall death the stain sits roughly five seconds before
the end, and for a death during an invasion it is placed where the invasion *started*.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x0391` | `RequestCreateBloodstain` | **M** (no reply) |
| `0x0392` | `RequestGetBloodstainList` | R/R |
| `0x0393` | `RequestGetDeadingGhost` | R/R |

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/bloodstain.go`. Memory-only, matching the
reference's default.

**Notes**

- `0x0391` is the one opcode here that registers no response callback — the single case where the PS3
  binary and the PC map agree on "no reply".
- The stain carries **two** opaque blobs: `data` (the stain itself) and `ghost_data` (the replay).
  `0x0393` serves the second on touch, and an unknown id must still get a reply with empty data, or
  the client retries forever over a stain that has simply expired from memory.
- **SotFS pools multiple deaths at one spot into a single stain that plays every replay.** The
  original build shows one death per stain, which is what the one-blob-per-stain model assumes. For
  SotFS this is a schema-shaped difference, not a cosmetic one.
- **`RequestGetAreaBloodstainList` (`0x0400`) does not exist on PS3.** SOTFS addition.

---

## 3. Ghosts — the drifting apparitions of other players

**What the player does.** Nothing. Translucent phantoms of players who are online *right now* drift
through the world, replaying their movement. They render in full detail: the other player's actual
armour and weapons are visible, and near bonfires they resolve clearly enough to read equipment and
whether the player is human. Non-interactive, on by default. In practice they are the game's live
population indicator, which makes them a useful smoke test on a private server.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03B1` | `RequestCreateGhostData` | R/R |
| `0x03B2` | `RequestGetGhostDataList` | R/R |

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/ghost.go`. Memory-only.

**Notes**

- Both are request/response and the client **retries until answered** — confirmed live by a client
  resending an identical 1367-byte `RequestCreateGhostData` twice. An unanswered
  `RequestCreateGhostData` was what made the Message menu appear broken. This is the canonical
  example of why "harmless" unimplemented opcodes are not harmless.
- Response field numbering is a trap: on PS3 `ghosts` is field **2**
  (`proto/DS2_Frpg2RequestMessage.proto:962`). The PC/reference proto's field 3 makes the client
  discard every list silently, because its parser tests only fields 1 and 2
  (`tasks/remaining-features.md` §7b). `TestGhostListResponseWireTags`
  (`internal/server/game/ghost_test.go:30`) asserts the wire bytes.
- **The Name-engraved Ring biases which ghosts appear** toward players who chose the same god. That
  is a matchmaking rule applied to `RequestGetGhostDataList`, and the server ignores it (§13).

---

## 4. Summon signs — ordinary co-op

**What the player does.** A player places a sign and waits to be pulled into a stranger's world.

- **White Sign Soapstone** (Mild-Mannered Pate, Forest of Fallen Giants). The full co-op item.
  **66m 40s**, minus time for every enemy the host kills, paused inside boss rooms. Pays a **Token of
  Fidelity** per boss cleared. **Cannot be used to enter an area whose boss is already dead** — this
  restriction is the entire reason the Small version exists.
- **Small White Sign Soapstone** (locked chest above Cardinal Tower). A DS2 novelty. The summoned
  player arrives as a **shade**, not a white phantom; the session is **8m 20s**, with the screen
  darkening as a warning at two minutes and one minute; **it works in areas whose boss is already
  dead**, and in areas with no boss; and **the shade is sent home the instant the host walks through
  a fog gate**. Pays a Smooth & Silky Stone regardless of outcome, and **does not** advance Heirs of
  the Sun or earn Tokens of Fidelity.
- **Heirs of the Sun** membership turns the member's white sign and phantom **gold** and swaps the
  boss reward to a Sunlight Medal.
- **Red Sign Soapstone** (bought from Titchy Gren for 5,000 souls after joining the Brotherhood of
  Blood; reusable, and it keeps working after leaving the covenant). Places a **red** sign: the host
  summons its owner as a hostile dark spirit for a consensual duel, which **incurs no sin**.
- **Dragon Eye** (Dragon Remnants: give Magerold the Petrified Egg). Places a dragon sign for a duel
  worth a Dragon Scale.
- Red and white signs are **mutually exclusive** — placing one removes the other.
- The host must be **human**; the sign's owner need not be, and is restored to human on being
  summoned. Cap: **2 friendly phantoms** in the original release, **3 in SotFS**.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x0394` | `RequestCreateSign` | R/R |
| `0x0395` | `RequestUpdateSign` | R/R (keepalive) |
| `0x0396` | `RequestRemoveSign` | R/R |
| `0x0397` | `RequestGetSignList` | R/R |
| `0x0398` | `RequestSummonSign` | R/R |
| `0x039A` | `RequestRejectSign` | R/R |
| `0x039B` | `PushRequestSummonSign` | P |
| `0x039C` | `PushRequestRejectSign` | P |
| `0x039D` | `PushRequestRemoveSign` | P |

The item used arrives as `SignType` on `RequestCreateSign` (schema-derived names, wire values real):

| Value | Schema name | Item — **INFERRED** from the name |
|---|---|---|
| 0 | `WhiteSoapstoneSunlight` | White Sign Soapstone, Heirs of the Sun member (gold sign) |
| 1 | `WhiteSoapstone` | White Sign Soapstone |
| 2 | `SmallWhiteSoapstoneSunlight` | Small White Sign Soapstone, Heirs of the Sun member |
| 3 | `SmallWhiteSoapstone` | Small White Sign Soapstone |
| 4 | `RedSoapstone` | Red Sign Soapstone (Brotherhood of Blood duel) |
| 6 | `Dragon` | Dragon Eye (Dragon Remnants duel) |

That six-value split maps exactly onto the five items above plus the gold variants, which is strong
independent support for the schema's naming — the enum has precisely the shape DS2's item set
requires, including the otherwise-odd "Sunlight" duplication.

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/sign.go`. Host↔summoner brokering confirmed between
two consoles.

**Notes**

- The server is a **broker, not a relay**: it hands the summoner's blob to the host with `0x039B` and
  steps out. Everything after that is peer-to-peer.
- `0x0399` is unused within the block — the sequence is `0x0394`–`0x0398`, then `0x039A`.
- **Sign types are not filtered by the server.** A red duelling sign and a white co-op sign go into
  the same store and are listed to whoever asks for that cell; the client filters. That works for
  two players and is wrong for a busy server. The game's Soul Memory range also differs per sign
  type (§13), and sign listings carry no Soul Memory filter at all (`sign.go` has none;
  `matchmaking.go` filters break-in and visitor lists only).
- **`SmallWhiteSoapstone` semantics are not modelled.** Its point is that it works where the boss is
  dead and the full soapstone does not. Neither the store nor the client's request carries boss
  state, so the rule is presumably enforced client-side. Unverified: if the server is expected to
  filter, small-soapstone co-op looks subtly broken rather than obviously broken.
- **"Dragon Talon" is not the dragon-sign item.** It exists in DS2, but as a *key item* that opens
  the door to Shulva for the Crown of the Sunken King DLC — nothing multiplayer about it. The dragon
  sign comes from the **Dragon Eye**, which the Dragon Remnants covenant hands out; it has its own
  documented Soul Memory range and 25-minute timer.
- `awareOf` tracking exists so a removed or disconnected host's sign vanishes from other worlds
  immediately rather than at the next poll.
- **`RequestGetRightMatchingArea` (`0x03FA`) exists on PS3 from v1.10 on.** The v1.00 binary has no
  code for it; v1.10 clients send it at boot. It feeds the bonfire warp screen's population
  highlight (*Not gaps*) and is answered by `matchingarea.go`, routed in `boot.go`. Answering a
  v1.10 opcode is harmless to a v1.00 client, which never sends it. See `versions.go`.

---

## 5. Invasions

**What the player does.** An invader uses a **Cracked Red Eye Orb** — consumable; DS2 has **no
unlimited Red Eye Orb at all**, in any edition, one of the loudest complaints about its PvP. The
invader must be human, in a PvP-enabled area. The invasion lasts fifteen minutes; killing the host
pays a Token of Spite and about 10% of the host's level-up cost in souls, and **accrues sin**. In
NG+ Titchy Gren sells Cracked Red Eye Orbs without limit, which is as close to unlimited invading as
the game gets.

The **Cracked Blue Eye Orb** is the mirror image: Blue Sentinels only, and it hunts a player
carrying **sin** rather than a random target. It pays no souls.

On the receiving end, **a hollow host can be invaded in DS2**, unlike DS1; hollow hosts are only
lowest priority in the queue. A host at a bonfire cannot be invaded. Burning a Human Effigy blocks
invasions in that area for about thirty minutes, and killing the area boss does it permanently and
for free — **except in the belfries, where neither works** (§6).

> **Two invadability rules the server does not model.**
>
> - **The red invasion cap is client-side, and it scales with the release.** The server brokers
>   invasions statelessly and never counts how many phantoms a host's world holds, so it will
>   broker a second red invasion into a world that already has one; the game decides who gets in.
>   SotFS allows **two** hostile phantoms at once (community consensus; two simultaneous guests
>   appear in the capture corpus, `tasks/invasion-timeline.md` rows 51/52, both Bell Keeper kind
>   14). The limit also rises as co-op phantoms are summoned (wiki.gg PvP), the same 2→3 scaling
>   the game applies to friendly phantoms (§4) and Bell Keeper greys (§6). **INFERRED** for the
>   original release's exact red cap; the wiki gives no formula. Modelling it needs per-host world
>   occupancy built from the session join/leave notifies (`0x03E8`/`0x03E9`, `0x03EA`/`0x03EB`).
> - **Dried Fingers resets the invasion cooldown.** DS2 runs an invisible timer after an invasion
>   ends: the host cannot be invaded again until it expires. **Dried Fingers** (item `62000000`,
>   unlimited uses) resets that timer immediately; in DS2 it is *not* a cap-raiser, which is what
>   DS1's Dried Finger was. The wire presence is `ItemUsingInfo.using_dried_fingers` on the `0x03B8`
>   status blob, which `matchmaking.go:244` logs in its diagnostic sweep and nothing gates on. The
>   cooldown is not modelled: a host who was just invaded can be offered again at once. Duration
>   **UNVERIFIED**.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03D2` | `RequestGetBreakInTargetList` | R/R |
| `0x03D3` | `RequestBreakInTarget` | R/R |
| `0x03D4` | `RequestRejectBreakInTarget` | R/R |
| `0x03B9` | `PushRequestBreakInTarget` — **confirmed live** | P |
| `0x03BA` | `PushRequestRejectBreakInTarget` (mode 0) — **confirmed live**: the invader's client acts on it | P |
| `0x0320` | `RequestSendMessageToPlayers` — carries the host's "allow" back to the invader | M / relay |
| `0x03ED` | `RequestNotifyKillPlayer` | M |

`BreakInType` on the request (schema-derived names): `0 = RedEyeOrb`, `2 = BlueEyeOrb`; the proto
enum has no member for `1` (`proto/DS2_Frpg2RequestMessage.proto:851-857`). **`1` is the Dark
Chasm of Old variant — INFERRED**, since no binary string names mode 1: a Dark Chasm invasion on
2026-08-05 sent BreakInType 1 and drew push `0x03BD` (mode 1, role 0; `breakInPushIDFor` uses the
raw `BreakInType` as the mode), and the session arrived as kind 7, chasm break-in
(`telemetry.go:84-86`). Wiki descriptions of the chasm agree.

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/breakin.go` plus `relay.go`. A real invasion
completed between two consoles.

**Notes**

- **This is the single biggest PS3-vs-PC divergence.** The PC map puts the BreakIn pushes at
  `0x03FB`–`0x03FD`. Those values have **no code at all** in BLUS41045. The PS3 client registers a
  **sixteen-opcode block, `0x03B9`–`0x03C8`** — four message types with four aliases each — and a
  server sending `0x03FB` is simply never dispatched. `opcodes_test.go` fails the build if any of the
  five forbidden opcodes is ever routed.
- **The whole block is assigned by one formula: `0x3B9 + 4*mode + role`**, mode being the request's
  own `BreakInType` and role `0`=Target `1`=Reject `2`=Allow `3`=**dead — no handler**. The four
  registration groups from the disassembly are the four modes, in registration order
  `(0x3BD 0x3BE 0x3C0 0x3BF)` mode 1, `(0x3C1 0x3C2 0x3C4 0x3C3)` mode 2,
  `(0x3B9 0x3BA 0x3BC 0x3BB)` mode 0, `(0x3C5 0x3C6 0x3C8 0x3C7)` mode 3 — and within a group the
  last two positions are swapped relative to numeric role order (target, reject, **dead, allow**).
  Mode 0's target `0x03B9` was confirmed by a live invasion; mode 2's target `0x03C1` by the Blue
  Sentinel sessions (kind 12); mode 0's allow `0x03BB` by the `0x0320` relay that carries the
  host's "allow" back. **There is no working Remove push for BreakIn at any mode**: the message is
  linked in but the manager never loads its vtable and the callback has no role-3 branch, so it is
  silently discarded on all sixteen ids. Confirmed at the instruction level in v1.00 and v1.10 —
  same masks, same jump table, only relocated; the derivation is in
  `tasks/remaining-opcodes.md` §D.
- **The chasm variant is why the area filter is coarse.** The Dark Chasm of Old is one 8-digit area
  (`40030000`) spread over three cells, and a Cracked Red Eye Orb reaches any of the three chasms in
  a single use — so target matching compares the coarse area id and never the cell. A cell filter
  breaks cross-chasm invasions, and the break-in push must carry the **host's** cell, not the
  invader's, or the host's client refuses the invasion in ~100 ms. The Abyss Phantom variant also
  explains the second session kind: chasm break-ins arrive as kind 7, ordinary red-orb break-ins as
  kind 5.
- **Abyss invasion.** Dark Chasm of Old is the Pilgrims of Dark covenant area — three chasms (cells
  `400310`/`400320`/`400330`). Multiplayer items used inside invade as an **ABYSS SPIRIT**. Area
  enemies hostile to Abyss Spirits; all Abyss Spirits hostile to each other; sessions can hold 6
  players. Cross-chasm brokering works via area-level filter. Type 1 passes through unnamed (the
  proto enum has no member for 1). Open: whether any server-side Abyss-specific behaviour is
  needed; the 6-player cap depends on the occupancy model above.
- **`PushRequestAllowBreakInTarget` is never sent by the server.** The host's client serialises it
  itself and tunnels it through `0x0320`. With that relay unhandled, invasions time out even though
  the break-in push lands. Any invasion-adjacent feature has the same shape.
- **The invader's client acts on `0x03BA`.** `pushBreakInRejected` sends the role-1 alias, `0x03BA` for mode 0 (`breakInPushIDFor` in `breakin.go`). Tested 2026-12-21 with the server forcing the rejection, one client and a Cracked Red Eye Orb in Forest of Fallen Giants: the server listed a synthetic target, the client sent `RequestBreakInTarget` (`0x03D3`), the server pushed `0x03BA`, and "Unable to find a world to invade" appeared at once (66 ms from list to push). Control with `0x03BC` (the role-3 slot, no handler in the client) pushed instead: the same sequence left the client on "Searching for world to invade" for more than 22 s, ending with the same message only at its own timeout.
- **A real host's decline is untested.** Whether the host's client sends `RequestRejectBreakInTarget` (`0x03D4`) when it declines an invasion needs two clients (`tasks/remaining-opcodes.md` §F item 1).
- `0x03ED` is the *killer's* report of a death the victim already reported with `0x03F1`. Counting
  both doubles every PvP death — a capture shows the pair arriving 55 ms apart from two consoles.
  The server does not count `0x03ED` (`TestNotifyKillPlayerDoesNotCount`,
  `internal/server/game/deathcount_test.go:125`).
- **The Crushed Eye Orb is not an invasion in the protocol sense.** It is a scripted, single-use NPC
  invasion against Licia of Lindeldt in the Majula rotunda. No second player is involved, so it
  produces no BreakIn traffic and has no opcode.
- **Sin is `StatsInfo.sinner_points` on the status blob.** The Cracked Blue Eye Orb gate enforces it
  server-side, because the client does not (`breakin.go`; *Not gaps*).

---

## 6. Covenant auto-summons — pulled into a world without a sign

This is what the protocol calls **Visitor**: three distinct covenant mechanics sharing one message
family. None involves placing a sign: a member equips a ring and plays on, and the game moves
somebody.

**What the player does.**

- **Bell Keepers** — joined at the marionette in **Belfry Luna** (Lost Bastille, Servants' Quarters) or
  **Belfry Sol** (Iron Keep, Ironhearth Hall); both entrances need a Pharros' Lockstone.

  > **Which side is which.** The two roles are asymmetric and easy to swap; swapping them produced a
  > bug.
  >
  > | | **DEFENDER** | **TRESPASSER** |
  > |---|---|---|
  > | Who | the covenant member, wearing the Bell Keeper's Seal | anyone who walks into a belfry |
  > | Where | almost anywhere in the world | inside Belfry Luna or Sol |
  > | Role | is **summoned to** the trespasser, as a grey spirit | is **invaded** |
  > | On the wire | offered as a target in the visitor list | **sends `RequestGetVisitorList`**, on entering the zone |
  >
  > The *trespasser* is the requester; the defender never asks for anything. "The trespasser is
  > summoned" is backwards and points a position check at the wrong player.

  A member wearing the **Bell Keeper's Seal** is auto-summoned as a **grey spirit** into the world
  of anyone trespassing in either belfry. **No healing items**, and the ring **cannot be unequipped
  mid-invasion**. Ten-minute timer. Winning pays a Titanite Chunk (~83%) or better; ranks at
  10 / 30 / 100 trespassers. On the trespasser's side, entering a belfry online gets the player
  invaded: human status is irrelevant and burning an effigy does not help. **Two grey phantoms at
  once in the original release, three in SotFS.**

  **The defender can be almost anywhere, but not everywhere.** From play, the covenant icon does
  not glow in a few places, and the client decides which. The likely explanation is already
  modelled — `online_activity_area_id` is 0 wherever the game does not host sessions, and
  `visitorPoolFor` returns None on that — so the discriminating test is whether a dark spot reports
  a *non-zero* activity area. Unmeasured (`tasks/remaining-opcodes.md` §F item 5).
- **Rat King** — joined via the Rat King after the Royal Rat Vanguard (Grave of Saints) or Royal
  Rat Authority (Doors of Pharros). **This one is inverted.** A member wearing the **Crest of the
  Rat** inside either rat territory pulls a non-member who walks into that area *in their own world*
  into **the member's** world as a hostile grey phantom. The member never leaves home; every enemy
  in the area is friendly to the member and hostile to the trespasser; the member can pre-arm
  Pharros' Contraptions with Lockstones. Ten minutes. The trespasser's objective is to reach the
  boss fog, not to kill the member, and the trespasser loses no souls on death. Kill reward: a Rat
  Tail and a Lockstone.
- **Blue Sentinels + Way of Blue** — Way of Blue is joined from Saulden in Majula immediately, with
  no prerequisites. Blue Sentinels needs a Token of Fidelity and Targray in the Cathedral of Blue.
  A Sentinel wearing the **Guardian's Seal** (and **human**, in a PvP-enabled area, without having
  burned an effigy) is auto-summoned as a blue **Arbiter Spirit** into the world of a Way of Blue
  member who is being invaded. A pulsing covenant icon by the HP bar marks eligibility; on arrival a
  **red eye floats above the invader's head**. The Sentinel cannot attack the host's regular
  enemies and **has no timer of its own**: it lasts as long as the invader's remaining clock. On the
  *victim's* side, being rescued needs **only Way of Blue membership** — not humanity, not the Blue
  Seal equipped. The one blocker is the host already being at the phantom cap.


> ### Two "bell" filters, and they are not the same thing
>
> The names are nearly identical; they answer different questions on different id spaces, and
> confusing them produced a wrong code change.
>
> | | **Who HEARS a rung bell** | **Who is a Bell Keeper trespasser** |
> |---|---|---|
> | Feature | the belfry bell toll, `0x03EF` | the Bell Keeper auto-summon, `0x03D5` |
> | Map | `bellEmitters` and `bellRegions`, `bellrange.go` | `bellKeeperCells`, `matchmaking.go` |
> | Id space | positions (`distance`) or **area** ids, 8 digits — `10160000` (`region`) | **cell** ids, 6 digits — `101640` |
> | Behaviour | a real gate, deliberately fails **closed** | **diagnostic only**, gates nothing |
> | Override | `DSO_BELL_BROADCAST` | none (edit the map) |
> | Write-up | `tasks/bell-broadcast.md` | this section, and §13 |
>
> **The toll filter is required (confirmed 2026-08-08).** An unfiltered synthetic toll claiming
> Belfry Luna rang in Belfry Sol and in Sinner's Rise. The client reads none of the message body —
> it sets a latch and the loaded map's script asks `IsBellRung()` — so a toll sent to the wrong map
> rings the wrong bell. The map id in the message decides nothing; only the server's choice of
> recipients does.
>
> The toll filter fails closed and the summon list fails open. For the toll, a false positive
> rings the wrong bell and players notice, while a false negative costs one person one toll, so
> silence is the safer error. For the summon it is the reverse: the client already gates on
> position when it enters the belfry, so a server-side cell list can only be a hand-built subset
> of what the client knows. It cannot add correctness, only subtract by being incomplete; the
> hand-built list missed two cells present in FromSoftware's own captures (`visitor.go:123-141`).

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03D5` | `RequestGetVisitorList` | R/R |
| `0x03D6` | `RequestVisit` | R/R |
| `0x03D7` | `RequestRejectVisit` | R/R |
| `0x03C9`–`0x03D1` | Visitor push block — **9 aliases for 3 message types** | P ×9 |

`VisitorType` selects which covenant (schema-derived names; the original author marked
`BlueSentinels` "guessing, needs validation"):

| Value | Schema name | Covenant |
|---|---|---|
| -1 | `None` | — |
| 0 | `BlueSentinels` | Guardian's Seal defence of a Way of Blue host — **INFERRED, flagged unverified in the schema itself** |
| 1 | `BellKeepers` | Bell Keeper's Seal |
| 2 | `Rat` | Crest of the Rat |
| 3 | `3` | unknown |

**Status in Lands Betwixt Reborn: implemented and CONFIRMED LIVE for all three covenants.**
`internal/server/game/visitor.go`. Structurally the invasion flow, not the sign flow — nothing is
stored, the server brokers between two live sessions and steps out.

Bell Keepers (`0x03CC` visit, `0x03CD` reject) and Rat King (`0x03CF`, `0x03D0`) each produced a
completed session; Blue Sentinels was confirmed on 2026-08-06 — a Sentinel summoned into an invaded
player's world, killed the invader, and everyone went home. Session kinds: 11 Sentinel, 15 rat prey.

**Notes**

- **The push ids are confirmed on the wire.** The block is `0x3C9 + 3*mode + role`; Bell Keepers
  (mode 1) on `0x03CC`/`0x03CD` and Rat King (mode 2) on `0x03CF`/`0x03D0` each produced a joined
  session. FromSoftware's live PC traffic corroborates it: `0x03CC` carries `PushRequestVisit` at a
  belfry, field for field with the server's.
- **`PushRequestRemoveVisitor` (`0x03CB`/`0x03CE`/`0x03D1` by mode) is never sent.** Telling a host
  its visitor left requires knowing which host a departing player was in, and no visit session is
  tracked. The phantom clears on the clients' own timeout instead.
- **The Rat King direction inversion is real, and the client absorbs it.** For Bell Keepers the
  covenant member travels to the trespasser; for Rat King the trespasser is dragged into the
  *member's* world. In BOTH cases the covenant member is the one who sends `RequestVisit`, and the
  client works out who actually moves from `type` — so one symmetric handler serves both, which is
  why a live Rat King summon worked without any direction-specific code. Confirmed 2026-08-05: the
  rat sent `RequestVisit` and the log recorded host=rat, guest=victim (`telemetry.go:97-100`).

  This is the opposite asymmetry from the Bell Keeper *list* request, where the trespasser is the
  requester: visit and get-list are asked by different sides.
- **The Blue Sentinel path has an asymmetry the server's model cannot express.** The Sentinel
  polls, but the *trigger* is an invasion happening to a third party. See gap 1.
- **The PC map claims `0x03C9` is `PushRequestNotifyRingBell`, "not registered".** On PS3 `0x03C9`
  *is* registered — as the first entry of the Visitor block. The ring-bell push id on this platform
  is `0x03EF`, not `0x03C9` (§15).
- **Matchmaking is applied and confirmed live.** Target lists are filtered by soul memory tier,
  pool and activity area (`matchmaking.go`); rejections went from 54 of 55 to zero. Bell Keeper's
  Seal reaches 1 tier down and 3 up. Guardian's Seal is **disputed** — sources split between 5/4 and
  7/6 — and the code uses the narrower 5/4 (`matchmaking.go:631`), because being slightly too
  strict shows up as "found nobody", which is easier to recognise than being too loose. See §13.
- **Range may also include physical distance, which the server ignores.** Believed real from play,
  unmeasured. `PlayerLocation.position` carries three floats in every status heartbeat and `applyStatus` reads
  only the two area ids from that message — so the server has every player's coordinates and does
  nothing with them. Either FromSoftware filtered on it, or it is transport for a summoned phantom's
  spawn point. The cheap test is two eligible players in one activity area, far apart.

---

## 7. Mirror Knight — the Looking Glass Knight's summoned phantom

**What the player does.** *Mirror Knight* is the pre-release name of the **Looking Glass Knight**,
the boss in **King's Passage, Drangleic Castle** — not Belfry Sol, which is a Bell Keeper belfry
with no boss. Partway through the fight the boss plants its mirror shield into the ground and
summons an ally: usually an NPC, but it can pull in a **real player, as a hostile**. A volunteer
leaves a **Red Sign Soapstone** sign anywhere in Drangleic Castle, by convention around the last
two bonfires in King's Passage, re-placing it every five or ten seconds to cycle through worlds
faster and to avoid being summoned by an ordinary host first. The prompt reads *"The Looking Glass
Knight summons you! Become a mirror squire, and vanquish the world master."* A Mirror Squire can
even **heal the boss** with Warmth or Great Heal. The boss holds up to two phantoms and replaces
them as they die. No covenant is required on either side, and it still works after the volunteer
has beaten the boss. Real-player summons are **rare** in practice.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x039E` | `RequestCreateMirrorKnightSign` | R/R |
| `0x039F` | `RequestUpdateMirrorKnightSign` | R/R (keepalive) |
| `0x03A0` | `RequestRemoveMirrorKnightSign` | R/R |
| `0x03A1` | `RequestGetMirrorKnightSignList` | R/R |
| `0x03A2` | `RequestSummonMirrorKnightSign` | R/R |
| `0x03A4` | `RequestRejectMirrorKnightSign` | R/R |
| `0x03A5` | `PushRequestSummonMirrorKnightSign` | P |
| `0x03A6` | `PushRequestRejectMirrorKnightSign` | P |
| `0x03A7` | `PushRequestRemoveMirrorKnightSign` | P |
| `0x03D8` | `RequestNotifyMirrorKnight` | M |

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/mirrorknight.go`. Two full fights
completed live 2026-08-05, both outcomes, including the return to the summoner's own world (commit
44e701f). Landing a summon took repeated sign re-placement.

**Notes**

- Unlike Visitor and QuickMatch there is **no alias guesswork**: all six requests and all three pushes
  are individually confirmed, with `cmpwi` on `0x3A6`/`0x3A7`/`0x3A5` visible in the MirrorKnight
  manager's own dispatcher.
- **No placement, by design.** `RequestCreateMirrorKnightSign` carries
  no `online_area_id` and no `cell_id`. That fits the mechanic exactly: the sign is placed *anywhere
  in the castle* and the boss, not a host walking over it, picks who to pull in. It is one global
  pool, so listing cannot filter by position. `SignData` still declares those fields `required`, so
  they go out as zero — an absent required field is rejected outright by the client's proto2 parser.
- Mirror Knight signs use a **disjoint id range** (`firstMirrorKnightSignID = 500000`) because both
  stores seed independently and the client caches by sign id without distinguishing the systems.
- `0x03A3` is unused within the block.
- `RequestGetMirrorKnightSignListResponse` has no `SignInfo` field, so unlike ordinary signs there is
  no known/new split; every match is sent in full each poll.
- `0x03D8 RequestNotifyMirrorKnight` is fire-and-forget; the server accepts and logs it
  (`mirrorknight.go:213-218`), and its `field_1` is unidentified (`tasks/unknown-fields.md:472`).
  **INFERRED:** it is the host's client announcing that the shield-plant summon has fired or that
  the fight has begun. Because the boss decides when to summon, it is the natural candidate for
  "the boss is now looking for a phantom", in which case the server is expected to *react* to it.
  Unverified (gap 4).
- Community lore claims the animation predicts whether an NPC or a player is coming (shield-plant vs
  sword-plant). Unsourced.

---

## 8. The duelling arenas

**Terminology.** *"Undead Match"* is **Dark Souls III** terminology, and DS3's version
is the one with 2v2, 3v3 and brawl modes. **DS2's arenas are 1v1 duels only.** There is no team mode
and no battle royale in this game.

**What the player does.** Two covenants run arenas, and they are separate venues:

- **Brotherhood of Blood** — Titchy Gren, in **Undead Purgatory** past the Executioner's Chariot,
  off Huntsman's Copse. Needs a **Token of Spite** present in inventory (never consumed).
- **Blue Sentinels** — Targray, at the **Cathedral of Blue** bonfire in Heide's Tower of Flame. Needs
  a **Token of Fidelity** present *on every queue*, which is why this arena is close to dead
  compared to the Brotherhood's.

Either way the player prays at one of **three statues**, each a vote for a different map — a
bridge over a lethal drop, a two-level labyrinth, a circular scaffolded stage on the Brotherhood
side; a labyrinth, a cross-shaped bridge over a pit, and an open stepped arena on the Blue side. If
nobody is queued at that map, the player is paired with someone from another, and **the higher
covenant rank decides which map is used**. Matches are capped at ten minutes. Healing items are
barred; healing spells are not.

Brotherhood rank is a **points** system: +1 per arena win *or* per blue phantom killed while
invading, **−1 per loss**, with ranks at 50 / 150 / 500. **The game shows no win/loss record and
there is no arena leaderboard** — players track it themselves.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03D9` | `RequestRegisterQuickMatch` | R/R |
| `0x03DA` | `RequestUnregisterQuickMatch` | R/R |
| `0x03DB` | `RequestUpdateQuickMatch` | R/R |
| `0x03DC` | `RequestSearchQuickMatch` | R/R |
| `0x03DD` | `RequestJoinQuickMatch` | R/R |
| `0x03DE` | `RequestRejectQuickMatch` | R/R |
| `0x03E0`–`0x03E7` | QuickMatch push block — **8 aliases for 4 message types** | P ×8 |

`QuickMatchGameMode`: `0 = Blue`, `1 = Brotherhood`.
**INFERRED, and it fits well:** these are the two *venues* — the Cathedral of Blue statues and Titchy
Gren's statues — not two match formats. That reading is what makes sense of a mode field in a game
with only one match format, and the schema's own sample `online_area_id` values (`10230000` and
`10310000`, with cells `102350` and `103140`) are two distinct places, exactly as expected.

**Status in Lands Betwixt Reborn: Working.** `quickmatch.go` implements all six handlers
(`0x03D9`–`0x03DE`) and the removal pushes. Introducing two players who are both waiting is
opt-in: `DSO_QUICKMATCH_AUTOPAIR`, off by default (`internal/config/config.go:198-210`,
`TestAutoPairIsOffByDefault`). A full duel completed live at Undead Purgatory.

**Notes**

- **Soul Memory is ignored entirely in the arenas.** A tier-1 character can be matched against a
  tier-45 one; this is the only place in DS2 with no range filter at all. Arena matchmaking needs
  the venue and nothing else; the absence of a Soul Memory filter here is intended, not a missing
  feature.
- The push block is **interleaved**, not grouped: odds `0x3E1, 0x3E3, 0x3E5, 0x3E7` are registered
  first, then evens `0x3E0, 0x3E2, 0x3E4, 0x3E6`. That interleaving is the documented precedent for
  suspecting the Visitor aliases might be interleaved too.
- `PushRequestAllowQuickMatch` is **client-relayed through `0x0320`**, exactly like
  `PushRequestAllowBreakInTarget` — both `0x0320` send sites in the binary sit inside functions that
  construct precisely those two classes. The generic `0x0320` relay (`relay.go`) carries it.
- `RequestRegisterQuickMatchResponse` and `RequestRejectQuickMatchResponse` are annotated "never
  received" in the schema, so the reply may be empty or absent. `0x03DF` is unused.
- **Map selection has no home in the protocol** — and needs none. Three statues per venue, and the
  higher-ranked player's choice wins, but `RequestRegisterQuickMatch` carries only area, cell,
  matching parameter and mode, and five captures from *different* statues are byte-identical. Map
  selection is negotiated peer-to-peer once the match is brokered (*Not gaps*).
- **Nothing in the protocol carries arena rank points**, which is consistent with the game showing
  no record.

---

## 9. The leaderboard — Champion's Tablet and Awestones

**What the player does.** Joining the **Company of Champions** at the **Victor's Stone** in Majula
hands the player the **Champion's Tablet**. Using it opens the game's one real online leaderboard:
the **top 100 members**, each with **name and number of Awestones offered**, scrollable across
several pages. Awestones drop from defeated red-phantom invaders (players and NPCs) and from a few
PvE enemies, and are offered at the Victor's Stone for rank at 10 / 25 / 50. **Awestones offered
while offline count toward rank but never appear on the tablet**: the ranking is a server-side
aggregate.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03F3` | `RequestRegisterPowerStoneData` | R/R |
| `0x03F4` | `RequestGetPowerStoneRanking` | R/R |
| `0x03F5` | `RequestGetPowerStoneMyRanking` | R/R |
| `0x03F8` | `RequestGetPowerStoneRankingRecordCount` | R/R |

**"Power Stone" is the Victor's Stone, and this board is the Champion's Tablet — INFERRED, but about
as well-supported as an inference gets.** There is **no item called a Power Stone in DS2**.
Meanwhile: DS2 has exactly one player-visible global leaderboard and it is the Champion's Tablet;
the covenant's currency is a *stone* offered to a *stone*; `RequestRegisterPowerStoneData` carries
an **`increment`, not a total**, which is precisely "N Awestones were just offered"; and
`RequestGetPowerStoneRanking` takes `offset` + `count` with a separate `RecordCount` call, which is
precisely the paging UI the tablet presents. Neither the decompilation nor any wiki says "power
stone"; the link is this document's inference.

**Status in Lands Betwixt Reborn: Working; list and Player Info confirmed in game 2026-12-21.** `internal/server/game/ranking.go`, persisted in `power_stone_rankings`, with unit tests. Opening the tablet sends `0x03F8` (record count), `0x03F5` (the player's own ranking) and `0x03F4` (ranking page), and all three are answered. The board's one stored entry (player 100000, character 4, score 50) rendered in the list, and *Confirm* opened its Player Info. Opening Player Info from the tablet sends no `0x03B5` (§14). Its *Profile* option hangs on a loading spinner because RPCS3 stubs `sceNpLookupNpIdAsync`, `sceNpLookupPollAsync` and `sceNpProfileCallGui` — an emulator limitation, not a protocol fault (`ranking.go:48-65`, commit 03062ea).

**Notes**

- Ranks are **derived on read**, so they cannot go stale against the scores they describe.
  `serial_rank` is a unique 1-based position; `rank` is a competition rank where ties share a value.
  The client's `offset` is 1-based.
- The submission increment is **bounded** (`maxScoreIncrement`). The board is persistent, so an
  unvalidated increment would let one modified client pin the top of it permanently.
- **Cap the board at 100.** The real tablet shows a top 100. `maxRankingPage` currently bounds a
  single page at 100 but nothing bounds the board's depth; matching the game is both cheaper and more
  faithful.
- **Keyed by `(player_id, character_id)`.** `RequestGetPowerStoneMyRanking` names only a character,
  but `character_id` is the client's local slot number, so the player id comes from the session
  (`ranking.go:100-103,177`; `internal/server/store/migrate.go:64-77`;
  `TestPowerStoneBoardIsKeyedByPlayerAndCharacter`).
- **The name rides in the record's `data` blob.** `PowerStoneRankingData` has no name field. Live
  submissions carry a 56-byte blob holding a couple of counters and the player's name in UTF-16,
  which the server stores and echoes; the client reads a fixed 50 bytes from it with no length
  check, so the blob stays 56 bytes (`ranking.go:67-73`).
- **Open: whether the stored name is the PSN online id or the character name.** The one stored entry's 56-byte record carries the UTF-16 name "comradesean", which equals that account's PSN id, so it does not distinguish the two. A stone offered by a character whose name differs from the PSN id settles it.

---

## 10. The world death counter

**What the player does.** Reads the plaque on the **stone monument in Majula** — the tall memorial by
the sea where Crestfallen Saulden sits. **Online it reports deaths worldwide**, across the whole
player base, a number that ran into the tens of millions on retail. **Offline the same plaque shows
the character's own death count instead.** It is not on a loading screen and not on the main menu;
this one interactable is the entire feature.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03F0` | `RequestGetTotalDeathCount` | R/R |
| `0x03F1` | `RequestNotifyDeath` | M |
| `0x03F2` | `RequestNotifyOfflineDeathCount` | M |
| `0x03ED` | `RequestNotifyKillPlayer` | M (see §5) |

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/deathcount.go`. Counts live and survives restarts.

**Notes**

- `RequestGetTotalDeathCount` has a **zero-byte payload** — no area, character or scope — so it can
  only be one world-wide total, and the in-game label reads "deaths worldwide". It is the *only* one
  of the four that needs a reply, and it *is* retried (twice, 5.3 s apart); that unanswered retry is
  what originally made the counter time out.
- `total_death_count` is `required`, so it must be set even at zero.
- `RequestNotifyOfflineDeathCount` exists because the client counts offline deaths locally and
  uploads them on reconnect. The batch is client-supplied and clamped at 10000; the counter is
  persistent, so damage from a modified client would outlive the session.
- **This monument is the same object as "the Majula obelisk".** Its reverse face carries the line
  *"The letters are worn beyond recognition."* — **string id 100 in `regulation<Language>.fmg`**
  (`docs/worn-writing.md`). The obelisk text and the death counter are two faces of one monument.
- **The obelisk face is writable** (since 2026-08-07). Not through an opcode of its own: the FMG is
  replaced wholesale over `0x038B`, keyed as the bare resource name `regulation.fmg`
  (`obelisk.go:28`). FromSoftware used the same message to announce all three Lost Crowns DLCs;
  those messages, and how to schedule new ones, are in `docs/worn-writing.md`.

---

## 11. The post-login banner

**What the player does.** On entering online mode a line of server text appears in the **upper left
of the screen**.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x0389` | `ManagementTextMessage` | P (special-cased in the dispatcher) |

**Status in Lands Betwixt Reborn: Working.** `internal/server/game/managementtext.go`, driven by
`DSO_MANAGEMENT_TEXT` (`Config.ManagementText`, `internal/config/config.go:109-115,311`); empty
disables the push.

**Notes**

- `0x0389` is one of only **three** push ids the client special-cases *by value* before its
  red-black-tree lookup (`0x0389` → `0x1587F60`, `0x038B` → `0x158B150`, `0x038C` → `0x1588218`), and
  handler `0x1587F60` builds an object whose `GetTypeName` returns
  `Frpg2RequestMessage.ManagementTextMessage`. No ambiguity, unlike the alias blocks.
- **It is not the Majula obelisk.** The obelisk's text is game data in the regulation archive (§10);
  a live console settled it.
- All five fields are genuinely required: `IsInitialized` at `0x162A6F8` masks the has-bits with
  `0x1F` and demands all five, recursing into the timestamp. An omitted field means the push is
  dropped in silence.
- It must be queued **behind** the login reply — the client will not proceed while a request/response
  is outstanding.
- **This channel is abusable.** In DS2 an ordinary player who could impersonate the matchmaking
  server could broadcast arbitrary text to other clients, used for harassment and — with malformed
  format strings — for crashes. The DS2 anti-cheat mod Blue Acolyte blocks incoming server
  announcement text for this reason, and the same class of bug in DS3 is CVE-2022-24125, which the
  relay recipient cap guards against (§18). Any feature that lets one client influence another's
  banner text inherits that history.

---

## 12. Announcements

**What the player does.** DS2's online boot has a "Retrieving information" step. The protocol carries
two lists — **changes** and **notices** — each entry with a header, a body and a timestamp, and the
client displays them without the player asking. FromSoftware used this for operational notices:
pending updates, scheduled downtime, server status. The final use was the shutdown notice on
**31 March 2024**, when the PS3 and 360 servers were retired.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03EC` | `RequestGetAnnounceMessageList` | R/R — **confirmed live** |

**Status in Lands Betwixt Reborn: Working, but empty.** `handleGetAnnounceMessageList` in `boot.go` returns both lists
present and empty.

**Notes**

- Sent immediately after `0x0386` with a 2-byte payload, and **it blocks boot** until answered.
- `changes` and `notices` are both `required`. Omitting either produces a message the client's proto2
  parser rejects — an empty list is not the same as an absent one.
- The reference uses this channel to deliver bans and warnings: return an announcement, then
  disconnect.
- **A non-empty response has never been rendered.** Where the two lists appear in the DS2 UI,
  whether both are shown, and what `AnnounceMessageData.unknown_1` selects are untested on PS3
  (observed as 20 / 104 / 24; the reference schema notes that changing it makes no visual
  difference, `proto/DS2_Frpg2RequestMessage.proto:98`). It is one of only two free-text
  server→client channels in the schema and the natural place for a server welcome notice (gap 3).

---

## 13. Matchmaking — Soul Memory, the Name-engraved Ring, the Agape Ring

**What the player does.** DS2 does not match on Soul Level. *"There is no level range matching in
Dark Souls 2."* It matches on **Soul Memory**: every soul the character has ever obtained, spent or
not, which only ever rises. Weapon upgrade level is not a parameter either. Soul Memory is banded
into **45 tiers**, and each multiplayer item reaches a different distance through them:

| Item / seal | Tier range | Session |
|---|---|---|
| White Sign Soapstone | −3 / +1 | 66m 40s |
| Small White Sign Soapstone | −4 / +2 | 8m 20s |
| Red Sign Soapstone | −5 / +2 | 15m |
| Dragon Eye | −5 / +5 | 25m |
| **Cracked Red Eye Orb** | **−0 / +4 — invaders can only punch up** | 15m |
| Cracked Blue Eye Orb | −3 / +3 | 15m |
| Bell Keeper's Seal | −1 / +3 (Name-engraved does **not** widen this) | 10m |
| Crest of the Rat | −1 / +3 | 10m |
| Guardian's Seal | −7 / +6 (disputed; the server uses −5 / +4, `matchmaking.go:631`) | invader's remaining clock |
| **Arena duels** | **no restriction at all** | 10m |

Tier 44 spans 45,000,000 to 359,999,999 souls, which is why the community calls anything past ~45M
"top tier": above it, Soul Memory effectively stops separating anyone.

Two rings modify this:

- The **Name-engraved Ring** (Sweet Shalquoir, Majula, 5,500 souls) is engraved with one of **ten
  gods** — Nehma, Caitha, Galib, Kremmel, Evlana, Hanleth, Nahr Alma, Zinder, Quella, Caffrey — and
  can be re-chosen freely by re-equipping. Between two players who **both wear it and picked the same
  god** it roughly doubles the co-op range (a −3/+1 White Sign becomes about −6/+4) and extends every
  session timer by **50%**. It also makes same-god players appear more often as ghosts. It cuts
  both ways: **a wearer's sign is invisible to a wearer who chose a different god**, while players
  not wearing the ring are unaffected. It does not touch invasions, red signs or the Dragon Eye.
- The **Agape Ring** (Straid, 5,000 souls, available once Soul Memory ≥ 30,000) absorbs every soul
  the wearer gains, so Soul Memory freezes — the enabler for stable low-tier duel builds, and the
  thing that undid Soul Memory's anti-twinking rationale. **It is not SotFS-exclusive: it arrived in
  Patch 1.10 on PS3/360/DX9.** Whether the target has it depends on which title update the console
  runs.

**Opcodes.** There is **no matchmaking opcode.** Matchmaking is a filter applied inside the listing
calls, using a `MatchingParameter` the client attaches to nearly every multiplayer request:

| Field | Meaning |
|---|---|
| `calibration_version` | must match, or the two players are on different regulations |
| `soul_level` | present, but DS2 does not match on it |
| `clear_count` | NG+ cycle — **Patch 1.10 relaxed NG↔NG+ matching**, so this field's meaning is version-dependent |
| `covenant` | observed values 0, 2, 4, 6, 7 |
| `disable_cross_region_play` | region lock toggle |
| `name_engraved_ring` | **INFERRED:** the chosen god, 0 meaning none. Ten gods fits a small integer exactly |
| `soul_memory` | the real matchmaking key |

Carried on `0x0394` (create sign), `0x0397` (list signs), `0x03D2` (break-in targets), `0x03D5`
(visitors), `0x03D9` / `0x03DC` (quick match). Live per-character state — area, covenant, soul memory
— also arrives continuously as the opaque `AllStatus` blob on `0x03B8` `RequestUpdatePlayerStatus`.

**Status in Lands Betwixt Reborn: Working for break-in and visitor lists.** `matchmaking.go` parses
the AllStatus blob with `applyStatus` and feeds soul-memory tiers and covenant pools into the
filters. Confirmed live 2026-08-06. Sign listings are not filtered.

**Notes**

- Unfiltered sign listings work on a two-console test server and are wrong for a busy one.
- **The ranges are per-item, and the item is knowable.** `SignType` names the soapstone;
  `BreakInType` and `VisitorType` name the orb or seal. A faithful implementation is a table lookup
  on data the server already receives. The arena is exempt entirely.
- The Name-engraved Ring **must** be honoured symmetrically if implemented — a sign hidden from
  mismatched ring-wearers is a rule about *listing*, not about summoning — and it is a **mutual**
  condition, applying only when both parties wear it.
- **The Agape Ring is invisible to the server.** It suppresses soul *gain*, so the server only ever
  sees a frozen `soul_memory`. Nothing to implement.

---

## 14. Being a player at all — identity, characters, and the character slot

**What the player does.** Chooses "play online", picks a save slot, and expects other players to see
their PSN name and their character over a summon sign, in a rating notification, or on the tablet.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x0386` | `RequestWaitForUserLogin` | R/R — **confirmed live** |
| `0x03B6` | `RequestUpdateLoginPlayerCharacter` | R/R — **confirmed live** |
| `0x03A8` | `RequestUpdatePlayerCharacter` | M |
| `0x03B8` | `RequestUpdatePlayerStatus` | M |
| `0x03B3` | `RequestGetLoginPlayerCharacter` | R/R |
| `0x03A9` | `RequestGetPlayerCharacter` | R/R |
| `0x03B5` | `RequestGetPlayerCharacterList` | R/R |

**Status in Lands Betwixt Reborn: Working for the write side, implemented for the read side.**
`internal/server/game/playerdata.go`. Player ids are persisted and stable per PSN account; characters
are persisted and keyed `(player_id, character_id)`.

**Notes**

- The registry routes **66** opcodes (`newRoutes`, `internal/server/game/boot.go`) — **65** of them
  Requests; the extra is `ServerPing`, which is not one.
- `RequestUpdateLoginPlayerCharacter` is the "Initializing online mode…" step. `character_id = 0`
  asks the server to allocate one; the store is consulted as well as the client's own list, because
  a client only volunteers slots it knows about.
- **`RequestGetPlayerCharacterList` is answered from the character store.** The response echoes
  `player_id` and `character_id` from the request and sets `character_data` to the stored blob for
  `(player_id, character_id)`, empty when none is stored (`handleGetPlayerCharacterList`,
  `internal/server/game/playerdata.go`). All three response fields are required
  (`proto/DS2_Frpg2RequestMessage.proto:1533-1537`); before this handler set them, the empty response
  failed to marshal and the request went unanswered; commit 487a1ea sets them. The request carries the same three fields,
  including a `character_data` blob; what the client means by it is unconfirmed by capture, so it
  is logged in full.
- **The `0x03B5` trigger is unobserved.** The client did not send it during the 2026-12-21 session (two accounts, 25 distinct request types sent, all answered). Ruled out: opening Player Info from the Champion's Tablet (§9). Remaining candidate: inspecting another player's sign or phantom, which needs two clients.
- **Character ids are slot numbers, not global ids.** `character_id` is the client's local slot, so
  every player has a character 1; characters and the leaderboard are keyed
  `(player_id, character_id)` and persist across restarts (`internal/server/store/migrate.go:50-77`).
  Player ids are `AUTOINCREMENT` from 100000 and stable per PSN account (`store/characters.go:19`,
  `TestPlayerIDIsStablePerAccount`).
- The PC map puts `RequestGetPlayerCharacterList` at `0x03A1`, which on PS3 is
  `RequestGetMirrorKnightSignList`. Do not follow it.

---

## 15. Ringing the bell

**What the player does.** DS2 has exactly two bells, in **Belfry Luna** (from the Servants'
Quarters bonfire in the Lost Bastille) and **Belfry Sol** (from Ironhearth Hall in Iron Keep). Each
entrance needs a Pharros' Lockstone and an illusory wall. Neither bell is struck: the player
**pulls a lever** in a side tower. In game, ringing is a **gate opener** — in Belfry Luna it raises
the portcullis blocking the fog to the Belfry Gargoyles; in Belfry Sol it opens the fog gate
onward. Online, the server rebroadcasts the ring as `0x03EF` `PushRequestNotifyRingBell`, and other
connected players in that belfry's map hear the toll.

**Ringing does not trigger, end, or affect invasions.** Bell Keeper invasions are triggered by the
host's *presence* in the belfry: a player is flagged a trespasser by being there and is invaded on
the way up, before reaching the bell. There is **no bell that summons the Bell Keepers**, no third
bell, and no bell in the Majula mansion. DS2 dropped DS1's Bells of Awakening model, where ringing
set a persistent world-state flag.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x03EE` | `RequestNotifyRingBell` | M (no reply) |
| `0x03EF` | `PushRequestNotifyRingBell` | P |

**Status in Lands Betwixt Reborn: Working.** `bell.go`. Both directions confirmed live 2026-08-06
(a muted non-participant heard the bell); the recipient filter proven required 2026-08-08. The
handler parses the payload, logs the ring, and rebroadcasts the toll as `0x03EF` to players whose
position is in earshot of the bell (`DSO_BELL_BROADCAST=distance`, the default), or whose area
is the belfry's map (`region`: Luna 10160000, Sol 10190000) (`bellrange.go`: within the bell sphere's radius + 129 of its centre, Luna 189,
Sol 479, from the client's own rule). `DSO_BELL_BROADCAST=everyone` sends to every player instead. Full write-up:
`tasks/bell-broadcast.md`.

**Notes**

- **Audible areas: partial walk results.** A test toll (`DSO_BELL_TEST_SECONDS=45`, unfiltered, 2026-12-21) was heard in the Lost Bastille at activity area 101670 (area 10160000, reached from Forest of Fallen Giants) and not heard in Forest of Fallen Giants (10100000) over two tolls; both match `bellRegions`. Area 10160000 therefore covers that part of the Lost Bastille as well as the Servants' Quarters bonfire. The walk stopped there: each bell's audible areas are to be derived from the game binary instead, and `bellRegions` set per bell from that.
- **`0x03EE` announces a successful belfry defence**, not idle telemetry. The host's client sends
  it after a covenant defender has beaten the host and the lever is pulled; the send is gated on
  EzState script command 130631 (`bell.go:39-47`). Observed live 2026-08-06.
- **`0x03EE` is not the event-chest trigger.** The Majula mansion has no bell, and the chest runs
  over `0x038B` (§17).
- One captured frame: `08 80 8f ec 04 12 00` — field 1 = 10160000 (Belfry Luna's map id), field 2
  empty, the serialiser's predicted shape. The receiving client reads none of the push body: it
  sets a latch and the loaded map's script plays that map's bell (§6).
- **Bell Keeper rank 3: the sources conflict.** Fextralife states rank 3 additionally requires
  having rung the bells in both belfries; wiki.gg lists only the 100 kills. On Fextralife's reading
  it is a flag on the player's own save, not a server event. A server *reply* to `0x03EE` in a
  capture would point at this mechanic.
- The reference schema comment on `RequestNotifyRingBell` reads *"Bells, this is for archdragon
  peak I believe"* — a **DS3** guess (DS3's Archdragon Peak bell summons a phantom). DS2 has no
  Archdragon Peak, and the message name is shared across both games' schemas, so the comment says
  nothing about DS2.
- The PC map lists a `PushRequestNotifyRingBell` at `0x03C9` and calls it "not registered". On PS3
  `0x03C9` **is** registered, as the first alias of the Visitor push block. The ring-bell push on
  PS3 is **`0x03EF`**, confirmed by the message's own `GetTypeName`.

---

## 16. Staying connected

**What the player does.** Nothing visible, until a connection fails and the player is dropped mid-invasion.

**Opcodes**

| Opcode | Message | Kind |
|---|---|---|
| `0x038D` | `ServerPing` | R/R |
| `0x038E` | `RequestMeasureUploadBandwidth` | R/R |
| `0x038F` | `RequestMeasureDownloadBandwidth` | R/R |
| `0x03B7` | `RequestBenchmarkThroughput` | R/R |
| `0x03EA` / `0x03EB` | `RequestNotifyJoinSession` / `LeaveSession` | M |
| `0x03E8` / `0x03E9` | `RequestNotifyJoinGuestPlayer` / `LeaveGuestPlayer` | M |
| `0x03F9` | `RequestNotifyDisconnectSession` | M |

**Status in Lands Betwixt Reborn: Working.** `connection.go` and `telemetry.go`.

**Notes**

- **The PC map calls all four of the first group DS3-only.** They are present in DS2 on PS3, at the
  same numbers, as full request/response pairs. The PC reference implements none of them for DS2, but
  every one of the eight messages involved is defined with **no fields at all**, so an empty reply is
  the complete answer rather than a stub.
- The periodic disconnects were reliable-UDP faults (RACK handling, sequence wrap, auth-token TTL),
  not an unanswered `ServerPing`; fixed and confirmed live 2026-08-05 (`tasks/remaining-features.md`
  §1).
- `RequestNotifyDisconnectSession` is not acted on: it carries a session identifier the server does
  not track, and dropping the wrong session would be worse than reaping it late.
- The guest join/leave notifies are the only record the server gets of a co-op or invasion session
  forming, since the peer-to-peer half is invisible to it. Their `field_2` is the session kind
  (`telemetry.go:77-95`). They are the raw material for per-host occupancy (the red invasion cap,
  §5) and for `PushRequestRemoveVisitor` (§6).

---

## 17. World statistics, and the content channel

**What the player does.** Kills things and buys things; the game reports both. Separately, DS2 was
a **live service with a real content channel**, known to players as *the chest in the basement of
the Majula Mansion*.

**The event chest.** Its contents were **set by the server**. Offline players
found the **default contents** — the Soul Vessel; "empty" is only true *after* a claim. While online
an item appeared in it automatically, and **the chest re-closed itself** to hold each new item,
including for players who had already opened it — the claim latch is **per-character**, not
per-account: any number of characters may each claim the same event. Bonfire Ascetics did not reset
it; reaching NG+ did. FromSoftware ran it **weekly through mid-2014** — not weekday-anchored (gaps of
6/7/7/6/7/7 days), with irregular DLC-tied slots after July — and the first week was an **unannounced
anomaly: Divine Blessing, 2–9 April 2014**. The announced cadence then ran: Petrified Something ×3 on
5 June, Twinkling Titanite ×2 on the 11th, Cracked Red Eye Orb ×5 on the 18th, Bonfire Ascetic ×4 on
the 25th, then Poison/Bleed Stones, Elizabeth Mushrooms, Smooth & Silky Stones, and a re-skinned
**Murakumo** on 22 July to coincide with the first DLC — a window that also overlapped an
unexplained **Rubbish** anomaly (~22–31 July 2014), possibly a glitch. The DLC2 and DLC3 launches
each carried a unique re-skinned weapon — a Blacksteel Katana (26 Aug – 5 Sep 2014; observed live
through 7 Sep, it ran ~2 days over) and a Longsword (30 Sep – 13 Oct 2014) — and **a four-weapon
event ran 5–12 February 2015**, tied to the *Scholar of the First Sin* release week rather than to
Patch 1.10 specifically, and the only period to start at 18:00 JST rather than 14:00. Those re-skins
were unobtainable through normal play — though cheat-engine tables and shop mods could have granted
them, and the pre-order weapons (Homunculus Mace, Bound Hand Axe) were separate items with different
stats — which is why there is still a real, confirmed Change.org petition asking for the chest to be
re-run.

**The reference schedule.** `config/schedules/majula-events-schedule.json` is a copy-and-edit reference, not auto-loaded; it reproduces the history above. Its dates and items come from the official treasurebox page (the Wayback 2014-07-30 capture of `contents.png`) and the wikidot table. The official page published item *names*, never ids, so every id in the file was name-matched against `docs/item-ids-0114.md` (calibration 0114) and carries that provenance, not official-page provenance. Six of those ids are confirmed by live claims (2026-12-21): Divine Blessing `60105000`, Elizabeth Mushroom `60035000`, Wilted Dusk Herb `60060000`, Poison Stone `61100000`, Twinkling Titanite `61000000` and Smooth & Silky Stone `50880000`. Every announced slot started 14:00 JST except the Feb-2015 finale (18:00). The Murakumo week is the only period with an official explicit end (Jul 31 23:59 JST); the official page listed it under a "Secret Item" slot with effect parameters identical to the real weapon — a pure cosmetic reskin. The Blacksteel week ran ~2 days past its announced end and the file seeds the observed end. A Nov-25 2014 Great Club announcement was reverted before it ever ran, so the file needs no entry for it. Prize quantities (×2–×5) live in the lot row's per-slot quantity byte (`+0x04`; `docs/regulation-format.md` section 8.1) and each item's `quantity` field; the full list, including Smooth & Silky Stone ×5, is in `tasks/majula-event-chest.md`. Some official weeks carried more than one item: the file's `items` array (1–10 entries per period) writes each into its own lot-row slot, and the finale seeds all four reskins (a player video shows them looted from the same chest). Whether the two July weeks were simultaneous or sequential pushes is unresolved, because no source records per-day dates. Obelisk provenance lives in `docs/worn-writing.md`.

**Opcodes**

| Opcode | Message | Kind | Status |
|---|---|---|---|
| `0x03F6` | `RequestNotifyKillEnemy` | M | Working — feeds `world.enemies_killed` |
| `0x03F7` | `RequestNotifyBuyItem` | M | Working — feeds `world.items_bought`, `world.souls_spent` |
| `0x038B` | `RegulationFileUpdatePushMessage` | P | **In use** — regulation-push transport; chest and obelisk, schedule-driven |
| `0x038C` | `PlayerInfoUploadConfigPushMessage` | P | Never sent — ruled out as a content channel: upload scheduling only |
| `0x0390` | NRLogging-related | — | Unidentified, never seen live |

**Notes**

- `RequestNotifyKillEnemy` batches: one message carries many `(enemy_id, count)` pairs.
- **The event schedule confirmed `0x038B` as the transport.** Every documented event has a **start
  date and an end date** — "5–12 February 2015", "26 August to 5 September" — and
  `RegulationFileDiffData` inside `RegulationFileUpdatePushMessage` carries **`start_at` and
  `end_at`**. That shape match is the implementation: chest and obelisk content is driven from the
  schedule file named by `DSO_SCHEDULE_FILE` over `0x038B`;
  `config/schedules/majula-events-schedule.json` is the shipped reference.
- `0x038B` is **confirmed to parse and to apply**: the client special-cases it, calls `ParseFromArray`, and replaces the resource in the running client. Confirmed live 2026-12-21: scheduled prizes paid out of the chest and the obelisk text changed. The 2026-08-06 claim that paid a Torch was the arm-only path: the pushed lot was discarded on the size check (below), and the Torch `60420000` is the stock content of row 10045500.
- **The chest is not a calibration problem.** Calibration 0114 — the only payload that changes
  `ItemLotParam2_SvrEvent.param` — installed successfully and the chest stayed empty. The lots are in
  the client's regulation and nothing appears, so something must *select* an active lot: the
  time-bounded `0x038B` push.

- **The candidate list is closed.** `0x038C` is ruled out — upload
  scheduling only, with no field that can carry an item, a file or a flag. The chest arms on a
  per-object claim counter compared against a threshold in `OnlineEventParam`; a new, higher
  threshold re-arms it exactly once, and both edits ride `0x038B`
  (`internal/server/game/eventchest.go`).
- **Operator note — the chest re-arms at map load.** The arm method may fire only when the chest's
  object is registered at area load, so a fresh push does not refresh a player already standing in
  the room: the player must leave and return.
- **Scheduled prizes pay out, with quantities and multi-item claims.** Confirmed live 2026-12-21 on a calibration 1.01 client, each claim made by leaving and re-entering the mansion basement and opening the event chest: Divine Blessing ×1 (threshold 3000); Elizabeth Mushroom ×3, Wilted Dusk Herb ×2 and Poison Stone ×5 in one claim (threshold 4000); Twinkling Titanite ×2 (threshold 5000); Smooth & Silky Stone ×5 (threshold 5001). The per-slot quantity byte is read as the item count, and a `03 01` row with several enabled weight-1.0 slots pays every item in one claim, not one weighted pick.
- **The lot table must match the client's calibration.** `ItemLotParam2_SvrEvent` is 28 rows / 3876 bytes in calibrations 0101-0113 and 32 rows / 4420 bytes in 0114, and the client discards a pushed param whose size differs from the loaded one. The 96-byte `OnlineEventParam` is the same size in every calibration, so a wrong-size lot still arms the chest, which then pays its stock Torch. `svrEventLotTableFor` picks the table from `DSO_REGULATION_PUSH_VERSION_REQUIRED` (below 11500: 0101-0113; 11500 and above: 0114), and the push log line carries `lot_bytes` (`internal/server/game/eventchestparam.go`, commit 688a469). `docs/regulation-format.md` section 8.1 lists the row differences.
- **Majula has two chests at the same coordinates:** the ordinary chest (lot 10045500 in `ItemLotParam2`, a Soul Vessel) and the event chest (object 10045510, which reads `ItemLotParam2_SvrEvent` row 10045500). On 2026-12-21 the first open gave the Soul Vessel from the ordinary chest.
- **A claim writes the threshold into the per-object counter.** The next server start on the same save needs a higher `DSO_MAJULA_EVENT_LOCKOUT_COUNTER` (or the next ladder step) for the chest to arm again.
- **Chest and obelisk land in one login.** The three login pushes (`regulation.fmg` at 0 s, `ItemLotParam2_SvrEvent.param` at 2 s, `OnlineEventParam.param` at 4 s; `RegulationPushGapSeconds` = 2) all applied in the same login, in four logins out of four.
- **Schedule boundaries re-push to connected clients.** With a dates-mode schedule switching at 19:00, the server logged "event schedule boundary crossed" at 19:00:00.057 and "event schedule re-push" for the online client and sent all three pushes; without a relog the chest paid the new period's prize (Smooth & Silky Stone ×5, threshold 5001) and the obelisk showed the new text after a map reload.

---

## 18. The client-to-client tunnel

Not a feature a player names, but load-bearing for two of them.

| Opcode | Message | Direction |
|---|---|---|
| `0x0320` | `RequestSendMessageToPlayers` | client→server: relay request |
| `0x0320` | (transport frame) | server→client: **how every push is framed** |

**Status in Lands Betwixt Reborn: Working.** `relay.go`, capped at 6 recipients. That cap is **CVE-2022-24125**
mitigation: without it a client can address the entire server and inject arbitrary pushes into every
session — the same class of bug that made DS2's announcement channel abusable (§11) and that became
remote code execution in DS3.

Two push classes are never built by the server at all — `PushRequestAllowBreakInTarget` and
`PushRequestAllowQuickMatch`. The client serialises them itself and tunnels them through here; both
`0x0320` send sites in the binary sit inside functions constructing exactly those two classes.

Push transport: the dispatcher at `0x158C138` keys on a u32 that could come from the header or from
a parsed field, which the decompilation cannot settle. The PC model (msg_type `0x0320`,
`msg_index 0xFFFFFFFF`, identity in the protobuf's first field) is correct on PS3, proven by a
rating notification arriving live and by the PC capture corpus (`tasks/remaining-opcodes.md`,
*Confirmed from live PC captures*).

---

# The gap list — player-facing features without a server answer

Everything below is something a DS2 player can observe or do that **no opcode in
`docs/protocol-map-ps3.md` explains**, or that the server does not yet model.

### Genuine gaps — a real mechanic, no candidate opcode

1. **Way of Blue's side of the Blue Sentinel rescue.** A Way of Blue member who is being invaded is
   supposed to have a Sentinel pulled in to defend them, and the victim needs **only covenant
   membership** — not humanity, not an equipped ring, no action at all. The Visitor implementation
   is *requester-driven*: a Sentinel asks for a list and picks a target. Nothing in the protocol
   lets a host announce that it is being invaded and needs help, and nothing lets the server tell a
   Sentinel *"go here now"* unprompted. Three possibilities, distinguishable by capture:
   - the Sentinel polls `RequestGetVisitorList` continuously and the **server** is expected to
     answer only with currently-invaded Way of Blue hosts — a *matchmaking* gap, since the server
     would need to know an invasion is in progress (it can: `0x03D3` passes through it);
   - the host's `RequestUpdatePlayerStatus` blob carries an unparsed "under invasion" flag;
   - one of the four unidentified opcodes (gap 5) is involved.
   Way of Blue was the most visibly broken covenant in the original release; the answer separates a
   client bug from a server policy.

2. **Negative blood-message ratings do not exist on PS3.** The rating dialog offers only "Rate", and `RequestEvaluateBloodMessage` carries no sign, so the handler's always-increment matches the client (§1). Not a gap; the entry keeps its number because gaps 3-5 are cited by number elsewhere in this document.

3. **Where announcements render.** The server answers `0x03EC` with empty lists, and non-empty
   content has never been sent (§12). A live-test gap.

### Ambiguities in features already built

4. **Whether `RequestNotifyMirrorKnight` (`0x03D8`) expects the server to act.** The boss decides
   when to summon, so a message announcing that is the one part of Mirror Knight that is not just
   "signs without placement". The server only logs it (§7).

5. **Four unidentified opcodes: `0x0387`, `0x0388`, `0x038A`, `0x0390`.** All client→server, sent
   from TOC-B net functions with no reachable Frpg2 message construction, so the vtable method
   yields nothing. **None has been observed live.** `0x0390` is the `NRLoggingMessage` uploader;
   the other three fire from one function (`0x16633A8`) early in boot. The leading hypothesis is
   that `0x038C` `PlayerInfoUploadConfigPushMessage`, whose three upload periods match the three
   opcodes, switches them on; sending `0x038C` once as a probe tests it
   (`tasks/remaining-opcodes.md` §C).

### Not gaps — recorded so they are not re-investigated

- **Sin** is `StatsInfo.sinner_points` inside the `0x03B8` status blob, a sub-message `matchmaking.go`
  parses per-field; `PlayerStatus` and `ItemUsingInfo` do not carry it. The Cracked Blue Eye Orb
  gate is enforced **server-side, because the client does not enforce it**: at least ten points,
  failing open when `StatsInfo` has never arrived so an absent field cannot exclude everybody.
  Confirmed 2026-08-06: with one sinner and one innocent online, a blue orb reported
  `skipped_no_sin=1`, returned only the sinner, and the session (kind 12) landed on the sinner.
  `sinner_points` fell 10→9 when the Sentinel killed the sinner; the client owns that arithmetic and
  the Cromwell payment.
- **The bonfire warp screen's population hint** (Patch 1.10 highlights the areas with the best
  chance of connecting) is `0x03FA` `RequestGetRightMatchingArea`, v1.10 only. The reply carries
  three `(online_area_id, population)` entries sorted by population, as in all 97 captured
  FromSoftware responses, and drives the orange glow on the bonfire travel screen, confirmed live
  2026-08-06 (`matchingarea.go`). `0x0387`/`0x0388`/`0x038A` are not involved.
- **The Majula event chest** is two param edits (the `ItemLotParam2_SvrEvent` lot row and the
  `OnlineEventParam` claim threshold) pushed over `0x038B`, driven by the event schedule (§17,
  `eventchest.go`). Confirmed live 2026-12-21: scheduled prizes, quantities and multi-item claims paid out.
- **Arena map selection** is negotiated peer-to-peer and never reaches the server. Five captured
  `RequestRegisterQuickMatch` payloads from different statues are byte-identical, MatchingParameter
  included, and the only relayed client-to-client message (`0x0320`) carries a NexusRevolution2
  join handshake — signature, version, the sender's PSN id twice, a session id — with no map field
  (`docs/protocol-map-ps3.md` §5.2.8, `quickmatch.go`).
- **Push aliases** are assigned by three formulas: BreakIn `0x3B9+4*mode+role`; Visitor
  `0x3C9+3*mode+role`; QuickMatch `0x3E0+2*role+(1-mode)`. Each manager is instantiated once per
  mode and registers every message type at its own slice of the block; the shared callback
  re-derives the role from the opcode offset, and the QuickMatch venue parity is inverted. Confirmed
  at the instruction level in v1.00 and v1.10 and implemented in `breakin.go`, `visitor.go` and
  `quickmatch.go` (`docs/protocol-map-ps3.md` §5.2, `tasks/remaining-opcodes.md` §D).
- **The Rat King direction inversion** needs no server code: one symmetric visit handler serves
  both covenants, and a live Rat King summon on 2026-08-05 recorded host=rat, guest=victim (§6,
  `telemetry.go:97-100`).
- **Champion's Tablet names** ride in the record's `data` blob, which the server echoes (§9).
- **Ringing a bell** is implemented: a gate opener in game and a `0x03EF` toll broadcast online,
  confirmed live 2026-08-06 (§15).
- **The Majula obelisk** is string id 100 in `regulation<Language>.fmg`, on the **same monument**
  whose plaque shows the world death count. It has no push of its own; it is written by replacing
  that FMG over `0x038B`, done live 2026-08-07 (`docs/worn-writing.md`).
- **The Agape Ring** suppresses soul gain client-side; the server sees a frozen number.
- **The Crushed Eye Orb** is a scripted NPC invasion against Licia. No second player, no traffic.
- **Covenant rank for everything except Company of Champions** — Bell Keeper kills, Blue Sentinel
  Tokens, Brotherhood duel points, Rat Tails, Sunlight Medals, Dragon Scales. None has an opcode
  because none needs one: they are local save counters, and the game shows no arena record. Only
  the Awestone board is server-side (§9).
- **Seed of a Tree of Giants**, arena healing restrictions, Company of Champions damage multipliers,
  phantom time limits, the 10-message cap, the 2-phantom cap — all client-side rules, invisible to
  the protocol.
- **`0x03FB`, `0x03FC`, `0x03FD`, `0x03FF`, `0x0400`** do not exist in this binary.
  `opcodes_test.go` (`TestNoForbiddenOpcodes`) fails the build if any is dispatched. `0x03FA` exists
  from v1.10 on only (`versions.go`) and is routed as `opRequestGetRightMatchingArea`.

---

## Sources

Player-facing behaviour only. Nothing here overrides `docs/protocol-map-ps3.md`.

**Covenants and PvP**
- [Bell Keepers — Fextralife](https://darksouls2.wiki.fextralife.com/Bell_Keepers) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Bell_Keepers)
- [Bell Keeper's Seal — wiki.gg](https://darksouls2.wiki.gg/wiki/Bell_Keeper%27s_Seal)
- [Belfry Luna — Fextralife](https://darksouls2.wiki.fextralife.com/Belfry+Luna) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Belfry_Luna)
- [Belfry Sol — Fextralife](https://darksouls2.wiki.fextralife.com/Belfry_Sol) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Belfry_Sol)
- [Rat King Covenant — Fextralife](https://darksouls2.wiki.fextralife.com/Rat+King+Covenant) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Rat_King_Covenant)
- [Blue Sentinels — Fextralife](https://darksouls2.wiki.fextralife.com/Blue_Sentinels) · [wikidot](http://darksouls2.wikidot.com/blue-sentinels)
- [Way of Blue — wiki.gg](https://darksouls2.wiki.gg/wiki/Way_of_Blue) · [Guardian's Seal — Fextralife](https://darksouls2.wiki.fextralife.com/Guardian's+Seal)
- [Brotherhood of Blood — Fextralife](https://darksouls2.wiki.fextralife.com/Brotherhood+of+Blood) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Brotherhood_of_Blood)
- [Company of Champions — Fextralife](https://darksouls2.wiki.fextralife.com/Company_of_Champions) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Company_of_Champions)
- [Heirs of the Sun — Fextralife](https://darksouls2.wiki.fextralife.com/Heirs_of_the_Sun)
- [Dragon Remnants — Fextralife](https://darksouls2.wiki.fextralife.com/Dragon+Remnants) · [Dragon Eye — Fandom](https://darksouls.fandom.com/wiki/Dragon_Eye_(Dark_Souls_II))
- [Sin (Dark Souls II) — Fandom](https://darksouls.fandom.com/wiki/Sin_(Dark_Souls_II))

**Items and summoning**
- [White Sign Soapstone](https://darksouls2.wiki.fextralife.com/White+Sign+Soapstone) · [Small White Sign Soapstone](https://darksouls2.wiki.fextralife.com/Small+White+Sign+Soapstone) ([wikidot](http://darksouls2.wikidot.com/small-white-sign-soapstone)) · [Red Sign Soapstone](https://darksouls2.wiki.fextralife.com/Red_Sign_Soapstone)
- [Cracked Red Eye Orb](https://darksouls2.wiki.fextralife.com/Cracked_Red_Eye_Orb) · [Cracked Blue Eye Orb](https://darksouls2.wiki.fextralife.com/Cracked+Blue+Eye+Orb) · [Crushed Eye Orb](https://darksouls2.wiki.fextralife.com/Crushed_Eye_Orb)
- [Dragon Talon — Fextralife](https://darksouls2.wiki.fextralife.com/Dragon_Talon) (a DLC key item, not multiplayer)
- [Co-op — wiki.gg](https://darksouls2.wiki.gg/wiki/Co-op) · [PvP — wiki.gg](https://darksouls2.wiki.gg/wiki/PvP)

**Matchmaking**
- [Online Matchmaking — wiki.gg](https://darksouls2.wiki.gg/wiki/Online_Matchmaking) · [wikidot](http://darksouls2.wikidot.com/online-matchmaking)
- [Soul Memory — wiki.gg](https://darksouls2.wiki.gg/wiki/Soul_Memory) · [Fextralife](https://darksouls2.wiki.fextralife.com/Soul_Memory)
- [Name-engraved Ring — Fextralife](https://darksouls2.wiki.fextralife.com/Name-engraved+Ring)
- [Agape Ring — wiki.gg](https://darksouls2.wiki.gg/wiki/Agape_Ring) · [Fextralife](https://darksouls2.wiki.fextralife.com/Agape+Ring)
- [Patch 1.10 — Fextralife](https://darksouls2.wiki.fextralife.com/Patch_1.10)
- [Soul Memory Ranges for Co-op and PvP — Steam guide](https://steamcommunity.com/sharedfiles/filedetails/?id=259425063)

**Bosses, messages, stains, ghosts**
- [Mirror Knight — Fextralife](https://darksouls2.wiki.fextralife.com/Mirror+Knight) · [Looking Glass Knight — Fextralife](https://darksouls2.wiki.fextralife.com/Looking+Glass+Knight) · [wiki.gg](https://darksouls2.wiki.gg/wiki/Looking_Glass_Knight)
- [How to be summoned by Looking Glass Knight — Steam guide](https://steamcommunity.com/sharedfiles/filedetails/?id=257137199)
- [Messages — Fandom](https://darksouls.fandom.com/wiki/Messages) · [message rating benefits — Gameranx](https://gameranx.com/updates/id/17788/article/dark-souls-2-rating-messages-provides-authors-with-benefits/)
- [Bloodstains — wiki.gg](https://darksouls2.wiki.gg/wiki/Bloodstains) · [Phantoms — wiki.gg](https://darksouls2.wiki.gg/wiki/Phantoms)

**Rankings, the death counter, and server-side content**
- [Champion's Tablet — wiki.gg](https://darksouls2.wiki.gg/wiki/Champion's_Tablet) · [Fextralife](https://darksouls2.wiki.fextralife.com/Champion's+Tablet) · [Fandom](https://darksouls.fandom.com/wiki/Champion%27s_Tablet)
- [Majula — Fextralife](https://darksouls2.wiki.fextralife.com/Majula) · [wikidot](http://darksouls2.wikidot.com/majula) · [Majula Mansion — wikidot](http://darksouls2.wikidot.com/majula-mansion)
- [Events — Fextralife](https://darksouls2.wiki.fextralife.com/Events) · [Majula chest weekly items — Giant Bomb](https://www.giantbomb.com/forums/dark-souls-ii-8967/check-the-chest-in-majulas-mansion-weekly-for-item-1487828/)
- [Online — Fextralife](https://darksouls2.wiki.fextralife.com/Online)
- [PS3/360 server shutdown — Video Games Chronicle](https://www.videogameschronicle.com/news/dark-souls-2-ps3-and-xbox-360-servers-are-shutting-down-in-march-2024/)

**Protocol context (background, not authority)**
- [Blue Acolyte / announcement-message abuse — LukeYui](https://www.patreon.com/LukeYui/posts/info-blue-and-of-148777896)
