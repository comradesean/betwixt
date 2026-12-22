# The belfry bell — what is settled, and the one thing that is not

> **This file is about the BELL TOLL — who hears a bell that has been rung.** It is not about the
> Bell Keeper covenant, which is a different feature with a confusingly similar name: that is the
> auto-summon that pulls a grey spirit into a trespasser's world, and it lives in
> `docs/features.md` §6. This file's filter works on **positions** (`bellEmitters`, `bellrange.go`);
> the covenant's works on **cell** ids (`bellKeeperCells`, `matchmaking.go`). Conflating the two
> has already caused one wrong change.

**Status: working end to end.** Since 2026-12-21 the server sends a toll only to players whose
reported position is in earshot of the bell rung, by the client's own rule (radius + 129 from
the bell sphere's centre; "Who can hear it" below). The area-based filter (`bellRegions`)
is kept as `DSO_BELL_BROADCAST=region`; its `DSO_BELL_REGION_<mapid>` override was removed. CONFIRMED means observed on the wire, read out of the executable, or
verified in game.

---

## THE RING AND THE TOLL, BOTH SIDES CAPTURED (2026-08-07, second capture batch)

The second batch has **279 minutes of two machines recording FromSoftware's live server at once**,
and — for the first time — `0x03EE`, the ring itself. Eight distinct bell events, three rung by a
captured machine. Machine identities come from the login response:
**LOCAL = 2910025, VM = 3473926**.

### CONFIRMED — `0x03EE` is sent by the HOST, after they die

Not by whoever pulls the lever. All three captured bells that follow a death come from the player
who was **invaded** and **killed**, seconds later. Who *heard* it varies, and the distinction
matters — the rule is not "the killer hears it", it is "everyone in range except the host who sent
it":

```
18:21:33  SELF-INVASION. VM was the phantom in LOCAL's world and killed it.
          18:21:39  LOCAL (host) sends 0x03EE.  VM, the killer, hears it.  LOCAL does not.

22:15:29  VM killed by an UNOBSERVED THIRD PARTY in VM's own world.
          22:15:43  VM (host) sends 0x03EE.  LOCAL hears it as an unrelated
                    BYSTANDER — LOCAL was not in that session at all.

22:54:08  LOCAL, as phantom, killed a third-party host.
          22:54:20  that host (3161263) REPORTS it.  LOCAL, who pulled the lever, hears it.
```

**Only the first is a self-invasion**, and it is the only session in this batch where both machines
were in the same world at a kill — 1 of 10 kills, 6 of 16 times a captured machine was invaded. The other two
cases involve third parties whose side was never captured, so they are single-ended.

Roles are read from the traffic: `0x03E8 NotifyJoinGuestPlayer` means a guest entered the
capturing client's world (it is the host, invaded); `0x03EA NotifyJoinSession` means the client
entered someone else's world (it is the phantom, invading).

**Nobody in this exchange is "the ringer" in the sense the field name suggests.** The INVADER
pulls the lever. The HOST's client is authoritative for its own world, so it is the one that
*reports* the ring with `0x03EE`, and `0x03EF` field 2 carries that reporting host's id. The
exclusion rule is therefore: the **reporting host** does not get the toll back. The invader who
actually rang it does — they are in the area like everyone else. `broadcastBellToll` excludes
`from.playerID`, the sender of `0x03EE` (`bell.go:433`) — the same player.

**A bell follows a kill only sometimes: 2 of 10.** Separated by role, out of 30 outcomes:

| role | outcome | n | followed by a bell |
|---|---|---|---|
| phantom (invaded) | killed the host | 10 | **2** |
| phantom | died | 10 | 0 |
| host (was invaded) | died | 10 | **2** (the same two, from the other side) |

**Cause, from play: the target often runs.** A successful kill frequently happens
far from the belfry, because the trespasser flees and the fight follows them, and the session ends
before the invader can get back to the lever. A kill is not a bell, and there is no missing
mechanism — the ratio is behavioural.

That is consistent with everything measurable here: the four kills that did produce a bell are
followed by the toll within 9.7-18.1 s, i.e. the lever was right there, while several silent kills
land at the very end of a session. It is not falsifiable from the wire, since nothing is sent
between the kill and the `0x03EE`.

Two alternatives are refuted by the corpus:

- **"Those were a different covenant."** No. Every visitor push in the batch is mode 1: `0x03CC`
  visit x41, `0x03CD` reject x1, `0x03CE` remove x13, and not a single Blue Sentinel (`0x03C9`-`CB`)
  or Rat (`0x03CF`-`D1`). All 426 `RequestGetVisitorList` requests carry type `BellKeepers`. Every
  one of the ten kills was preceded by a Bell Keeper visit push 45-170s earlier.
- **"The bell was already rung in that world."** No. Seven of the ten were the FIRST invasion of
  that host, and six of those seven were silent. The one host invaded repeatedly (3428695, three
  times) produced no bell even on the first.

The difference is not the covenant and not a per-world cooldown. It is whether the lever was
pulled, which the protocol cannot see: nothing is sent between the kill and the
`0x03EE`, and a lever that is never touched looks exactly like one that is.

This confirms field 2 of the visit push is the **host** player id — the self-invasion
at 18:21:33 names host 2910025, which is LOCAL.

### SETTLED — the toll does NOT cross between Belfry Luna and Belfry Sol

A third capture batch (2026-08-08, 61 captures, ~6 GB) was gathered deliberately to test this: one
character slain and the invader pulling the lever, with the other character parked either in the
same belfry or the other one.

Classified by POSITION rather than the reported area id, because positions separate the two
belfries with nothing in between — Luna sits at x ≈ −185, Iron Keep/Sol at x ≈ −575…−840 — and
position updates arrive far more often than area updates, so the fixes are fresh.

Across all three batches, every toll and both machines:

| | heard it | silent |
|---|---|---|
| machine in the **same** belfry's map as the bell | **27** | 2 |
| machine in the **other** belfry's map | **0** | **6** |

**THE DELIBERATE TEST, 2026-08-08 04:39:42 — the cleanest case in the corpus.** The listening
client was parked at the **Servants' Quarters bonfire in Lost Bastille**; the other client died in
Iron Keep and the invader pulled the lever:

```
LOCAL  rings a SOL bell (map 10190000) from Iron Keep, cell 101950, at 04:39:42
       and again at 04:39:54 -- the same double ring seen at 18:21:39/51
VM     -341s  pos (-184.4, 7.2, 534.3)     Servants' Quarters
       -163s  pos (-184.4, 7.2, 534.5)
              <<<< BOTH RINGS
        +74s  pos (-184.4, 7.2, 534.5)     unmoved
NO 0x03EF EXISTS ANYWHERE IN THE CORPUS FOR EITHER RING.
```

Stationary, position pinned on both sides, and the toll was never delivered. **A Sol toll does not
reach Lost Bastille.**

> **Method note.** A query keyed on `0x03EF` misses a ring whose toll is delivered to NOBODY; that
> event exists only as a `0x03EE` with no answer. Cross-check rings against tolls.

**Six for six: a player standing in Lost Bastille / Belfry Luna never hears an Iron Keep/Sol bell.** The
controls are in the same table — the same machine, minutes apart, hears Sol bells whenever it is
standing in Sol. On 2026-08-08 the VM sat in Luna through four consecutive Sol rings (23:28:57,
00:22:55, 00:27:07, 01:10:08) and heard none of them, its position unchanged at
`(−184.4, 7.2, 534.0)` across the whole run; it then moved to Sol and heard the next two
(02:00:12, 02:06:05).

`bellRegions` in `bell.go` is therefore right where it has been tested: a Luna toll must not
reach Sol, and vice versa. **Area `10160000` contains Servants' Quarters as well as Belfry Luna** — the parked listener at
`(-184.4, 7.2, 534)` is at the Servants' Quarters bonfire, identified in game, and it reports
`10160000`. The listener was in Lost Bastille (Servants' Quarters) for essentially the whole corpus.

That makes the Luna direction answered too, from the same seat: the listener at Servants' Quarters
**did** hear Luna bells (05:41:17, 05:41:29, 21:24:00, 22:15:43) and **never** heard a Sol one.

**ACCEPTED GAP, not an open question: the mirror case.** Whether a Luna toll reaches Iron Keep was
never tested — no Luna bell in any batch rang while a client stood there — and it is being left that
way deliberately. Arranging one costs a great deal for very little: the ring requires being killed by
an invader who then bothers to walk to the lever, and three capture batches over roughly fourteen
hours of belfry play produced **six rings in total**. The direction that was tested is clean at six
for six, and there is no reason in the message to expect the two belfries to behave differently —
`0x03EE` and `0x03EF` are byte-identical between them apart from the map id. Treat the rule as
symmetric.

### THE FILTER IS REQUIRED — confirmed by direct experiment, 2026-08-08

Run on this server, where a synthetic toll can be fired on a timer with nobody dying: the test
path sends to **every session regardless of location**, and the toll carried `field 3 = 10160000`
(Belfry Luna). The client then walked from Luna cells into **Belfry Sol** (cell `101910`) — and the
bell rang there too.

**So the client does not mute on the map id.** It sets a boolean latch and the loaded map's script
asks `IsBellRung()`; the script asks in more than one map. A toll delivered to the wrong map
therefore rings the WRONG BELL, which is a visible defect rather than a missing packet.
`bellRegions` is load-bearing, not an optimisation.

**A second run found the same thing further out.** With the toll still claiming Belfry Luna, the
player rode the elevator up into **Sinner's Rise (`10170000`)** — silent below, audible partway up,
ringing at the top. So the set of maps whose script answers `IsBellRung()` includes at least:

| map | |
|---|---|
| `10160000` | Belfry Luna + Servants' Quarters |
| `10190000` | Iron Keep + Belfry Sol |
| `10170000` | Sinner's Rise |

**So `bellRegions` may be too NARROW, not too wide.** It sends each toll to one
map only, so a player in Sinner's Rise gets nothing from the server — while the client would plainly have
played something. Whether FromSoftware sent it there is still unknown, and the PC captures cannot
say: no client was ever in `10170000` when a bell rang.

A partial walk on 2026-12-21 (`DSO_BELL_TEST_SECONDS=45`, unfiltered synthetic toll claiming Belfry Luna) heard the toll in Lost Bastille (area `10160000`, activity area `101670`, reached from Forest of Fallen Giants) and did not hear it in Forest of Fallen Giants (`10100000`) over two tolls. Both results match `bellRegions`. Lost Bastille at activity area `101670` reports area `10160000`, the same id as Belfry Luna; before this only the Servants' Quarters bonfire was recorded under that id. Under the current rule a player there already receives Luna tolls (`bellReaches`).

The walk was stopped there. The plan is to derive each belfry's audible areas from the client binary (which maps' scripts play the toll for which bell) instead of walking, then set `bellRegions` per bell from that.

### `10140000` REMOVED from Belfry Luna's region

The same experiment retires the only evidence for it. That entry cited a synthetic toll being heard
"in the Lost Bastille" — but the synthetic path is unfiltered, so hearing it there shows only that
the map's script plays a bell, never that FromSoftware would have targeted it. The observation
cannot support the claim it was cited for.

The PC captures do not support it either: the listener who heard Luna tolls from "the Lost Bastille"
was at the **Servants' Quarters bonfire, which reports `10160000`** — the same map as the bell. No
client was ever in `10140000` at all.

Dropped on the project's own stated principle: a false positive rings the wrong bell and players
notice; a false negative costs one person one toll. Re-add it only if a client standing in
`10140000` is shown to receive a Luna toll from FromSoftware's server.

**Two same-zone silences remain unexplained**, both in the first batch, and both with the same
shape:

| | bell | machine that heard it | machine that did not |
|---|---|---|---|
| 09:12:16 | Sol | LOCAL, in Sol — had killed the reporting host 18 s earlier | VM, also in Sol |
| 09:47:24 | Luna | VM, in Luna — had killed the reporting host 10 s earlier | LOCAL, also in Luna |

In both, the machine that heard it was inside the ringing host's world and the silent one was not.
That is 2 of 29 same-zone cases, and the later batches contain many same-zone hearings by machines
that were *not* in the ringing world — so world membership is not a general requirement. Recorded
as an open residual rather than explained.

### TESTED AND REFUTED — the ringing host's country does not decide who hears it

Raised from play: invading a Russian host, the bell did not ring for the listening client. The
peer addresses already in the pcaps test it.

**DS2 sessions are PEER TO PEER, and the invaded host's IP is in every capture.** Besides the two
FromSoftware ports, every invasion has a heavy UDP flow to one peer whose lifetime
matches the game session exactly — it opens 13-16 s before `0x03EA` (connection setup) and its last
packet lands on the same second as `0x03EB`:

| bell | game session | peer flow | packets |
|---|---|---|---|
| 09:12:16 | LOCAL join 09:10:24, leave **09:12:15** | `93.42.45.121` 09:10:11 - **09:12:15** | 8,538 |
| 09:47:24 | VM join 09:45:41, leave **09:47:31** | `93.234.202.118` 09:45:25 - **09:47:31** | 7,177 |
| 02:00:12 | LOCAL join 01:59:23, leave **02:00:19** | `76.32.35.146` 01:59:11 - **02:00:19** | 4,773 |

Countries come from the RIRs' own `delegated-*-extended-latest` files, looked up **offline** — the
whole allocation table is fetched once and every lookup is local, so no player's address is sent
anywhere. `corpus/` is gitignored for the same reason; the flow dump lives in a scratch directory
and is not in the repo.

**The result, restricted to bystanders who were in the bell's own map** (cross-zone cases are
excluded — those are settled above and would otherwise swamp the table):

| ringing host | bystander heard | bystander silent |
|---|---|---|
| US | 4 | 0 |
| LOCAL/VM | 2 | 0 |
| BR | 1 | 0 |
| TR | 1 | 0 |
| **DE** | **1** | **1** |
| IT | 0 | 1 |
| unknown | 2 | 0 |

**Non-US ringing host: bystander heard 3, silent 2.** A Brazilian host and a Turkish host both
produced tolls that a same-zone bystander heard, and **Germany appears on both sides** — 21:24:00
heard, 09:47:24 silent. Same country, opposite outcomes. The hypothesis does not survive that.

What this does not rule out: a coarser grouping than country, or a ping-based rather than
geographic notion of region. But BR and TR being heard makes any simple geography unlikely.

**The same data shows DS2's matchmaking was genuinely global** — hosts in IT, DE, PL,
BR, TR and US inside a few hours of belfry play from one US client.

**The two silences are treated as OUTLIERS from here on.** Both are in the first batch (09:12:16,
09:47:24); every same-zone case in batches 2 and 3 was heard. Two candidate causes were raised from
play — server congestion, and cross-region play having been set to unrestricted to get more
invasions — and neither is testable against this data:

- **The cross-region toggle is ruled OUT by timing.** `disable_cross_region_play` really was toggled
  (see below), but the first change is at **08-07 23:50:18**, fourteen hours after both silences. At
  09:12 and 09:47 both machines had been sending the same value since login.
- **Congestion is not visible on the wire.** Nothing in the capture reports server load, and a push
  that was never sent looks exactly like one that was dropped.

So: recorded, not explained, and not treated as evidence about the delivery rule. 2 of 13 same-zone
cases, both inside one three-hour window on one night.

### What the toggle DID settle: `disable_cross_region_play = 1` is not a restriction

Testing the toggle hypothesis needed the flag's history, and having both that and the host countries
answers a question `tasks/remaining-features.md` had listed as unresolvable from the protocol alone:
**which way round field 8 runs.**

It changes: LOCAL flips it five times and VM three, all on 08-07 23:50 or later. Cross-referencing
every invasion against the value the capturing client sent at the time:

| client's `disable_cross_region_play` | US hosts invaded | non-US hosts invaded |
|---|---|---|
| **1** | 15 | **39** |
| 0 | 4 | 2 |

**With the flag at 1 the captured clients were matched into 14 different countries** — FR, CN, IT, RU, JP, DE, PL, UA,
SE, DZ, AT, BR, TR, GB — so whatever field 8 means, **1 is not a restriction that FromSoftware
honoured**. The reference schema's name is the original author's guess and should be treated as one.
The `f8 = 0` sample is only six invasions and settles nothing on its own.

### The evidence behind it, and what is still unmeasured

> Tolls do not cross belfries. A reading of 22:15:43 as a crossing used the *nearest* status fix
> instead of bracketing the bell; bracketed, both players were in Luna (below).

Bracketing each bell with the last fix before and the first after:

| time | bell map | LOCAL | VM | verdict |
|---|---|---|---|---|
| 18:21:51 | Luna | Luna, **missed** | Luna, got | LOCAL is the reporting host |
| 18:32:48 | **Sol** | Sol at −29s, Luna at +10s, **got** | Luna, **missed** | VM in the wrong map missed it |
| 21:02:17 | Luna | Luna, got | Luna, got | both in map |
| 21:24:00 | Luna | Luna, got | Luna, got | both in map |
| 22:15:43 | Luna | Luna at −581s, Sol at +75s, got | Luna, **missed** | VM is the reporting host |
| 22:23:57 | Sol | Sol, got | Sol, got | both in map |
| 22:39:58 | Sol | Sol, got | Sol, got | both in map |
| 22:54:20 | Sol | Sol, got | Sol, got | both in map |

**Every one of the eight is consistent with "delivered to players in the bell's map, except the
reporting host."** Nothing requires cross-map delivery.

22:15:43 is not a crossing: LOCAL's nearest fix was Sol, 75s *after* the
bell — but the fix *before* it says Luna, and the reporting host moved to Sol in the same window, so both
players were plainly in Luna at the ring and travelled together afterwards. Using the nearest fix
rather than the bracket inverted the answer.

**18:32:48 is positive evidence for the filter**, and the only such case here: a Sol bell, with the
VM sitting in Luna throughout, and the VM did not receive it.

**Not established:** the *width* of the region beyond each belfry's own map (Sinner's Rise, above).
Nothing in this batch tests it; every player in it was in a belfry.

## The chain, confirmed end to end

```
covenant defender is summoned into a belfry
  → defeats the HOST                      (the lever is not interactive before this)
  → pulls the lever
  → client sends 0x03EE  RequestNotifyRingBell
  → server relays 0x03EF  PushRequestNotifyRingBell
  → receiving client sets a latch; the loaded map's script plays ITS OWN bell
```

Each arrow was established separately:

- **The trigger** — the lever cannot be pulled until a covenant defender kills the host. The
  prompt does not exist before that. Confirmed in play; it explains
  five earlier solo rings that produced nothing.
- **`0x03EE` is genuinely the bell** — `GetTypeName` returns
  `Frpg2RequestMessage.RequestNotifyRingBell` from this binary, not from the PC protos.
- **It is reachable in retail** — the send is gated on EzState command **130631**, which
  appears in exactly two of the game's 475 scripts: `event_m10_16_00_00.esd` (Belfry Luna)
  and `event_m10_19_00_00.esd` (Belfry Sol). Nowhere else.
- **The payload** — `08 <varint mapid> 12 00`, captured live as
  `08 80 8f ec 04 12 00` = map `10160000`, second field empty. This matched the shape
  recovered from the client's serialiser *before any frame had ever been seen*.

## `0x03EF` — the client reads none of it

The consumer was resolved by breakpoint at `0x15D0924` (read `CTR`), landing on a
pointer-to-member thunk at `0x68BCC8` and thence the real handler:

| | v1.10 | v1.00 |
|---|---|---|
| real consumer | `0x6E4F14` | `0x6AD174` |
| `SetPushSink` | `0x15CF28C` | `0x156514C` |
| `IsBellRung` (notifier `vt+0x90`) | `0x6E0228` | `0x6A83D8` |
| `ClearBellRung` (notifier `vt+0x94`) | `0x6E0248` | `0x6A83F8` |

Re-read 2026-12-21 in both builds (v1.00 `EBOOT.elf` from the disc, v1.10 from
`dev_hdd0/game/BLUS41045`): the consumer's first instruction is `cmpwi r4,0`, and when `r4`
is non-zero it returns without setting the latch. It never reads `r5`/`r6` or any payload
bytes. `r4` is most likely a status code, 0 on a normal delivery, since a pointer or a
non-empty size there would mean the bell never rings. Apart from that test, its entire
effect is:

```
this->0x10 = 1        // a boolean latch
```

A per-frame update (`0x6ABD04` v1.00, a virtual taking the frame time) tests and clears the
latch and, when set, writes 1 to a second flag at `+0x224`. `IsBellRung` reads that flag and
`ClearBellRung` zeroes it. Nothing else writes 1 to it; the only other writers zero it (the
constructor `0x6AC21C` and a virtual reset `0x6AC330`, vtable `0x1C26300` slot 5, whose
callers are not yet found). **So the flag stays set until a script clears it or the reset
runs.** If the reset does not run on map load, a toll received away from both belfries rings
later, when a belfry map loads. Untested. **Every field of the push is inert on PS3.** Field
1 is not read by the handler, fields 2, 3 and 4 are not read by the consumer.

Tested rather than assumed: field 3 was set to Belfry Luna's cell (`101640`) instead of the
literal `0`, and nothing changed.

## Consequences

- **The latch is a boolean, not a counter.** Several rings arriving between script polls
  collapse into a single toll.
- **The client cannot tell which bell rang.** Proven: with server-side filtering disabled, a
  player in Iron Keep heard **Belfry Sol's** bell while the toll carried Belfry Luna's map
  and cell. Whichever belfry map is loaded plays its own bell.
- **The client's own packet is sufficient to identify the bell.** The two belfries are in
  different maps (Luna `10160000`, Sol `10190000`), one belfry each, so the map id in
  `0x03EE` is unambiguous. No finer location is needed.

## Who can hear it: the scripts and the sound data (2026-12-21)

Read from the PS3 disc data (`BLUS41045` `GameData.bhd/bdt`, `sound/`) and both EBOOTs.
Addresses are v1.10 unless marked.

### The scripts

- Only `event_m10_16_00_00.esd` (Luna) and `event_m10_19_00_00.esd` (Sol) play the bell.
  A third file that contains the value 140611, `event_m20_21_00_00.esd`, holds it as one of a
  run of consecutive state ids (140600, 140609, 140611, 140613…), not as a command.
- **140611 is not a bell check.** Parsed structurally, it is a bank-1 command used beside
  `140601` and `140651`, and the script then waits on `f140001(n)`. The `f140001` handler
  (`0xA12D88`) asks a timer manager about slot `n`, so these are timer commands. An earlier
  note called 140611 the `IsBellRung` condition; that was wrong.
- The bell event is group 4010 in Luna and group 10010 in Sol. Each calls a subroutine group
  with `(region, 1, 1, 1)`: Luna region 12000, Sol region 10010. The subroutine waits on a
  timer, then plays the region's sound three times with `131201(region)`, waiting on `f3()`
  between plays. **Nothing in either script tests the toll flag or a distance.** Native code
  must start the event when the flag is set; that code is not yet found.
- `131201` (`0xA17184`) resolves the region and calls `0xA42288` →
  `0x936C60` → `0x931840`, which starts the sound objects the map created for that region
  (`0x931210`). No distance test on that path.

### The sound

- The bell is FMOD event **`a009601111`** (the MSB sound id 9601111 with an `a` prefix),
  playing wave `o009601100`. It exists only in the `frpg2_m1016` and `frpg2_m1019` banks.
  **The `frpg2_m1017` bank has no bell event.**
- The two copies are identical apart from a sound-definition index:

| Field | Value |
|---|---|
| Mode | `0x04080010`: FMOD Ex `3D` `0x10`, `WORLDRELATIVE` `0x80000`, `CUSTOMROLLOFF` `0x4000000` |
| 3D min / max distance (by position in the record, not confirmed by name) | 60 / 1500 |
| User properties | `playDistance` 129.0, `stopDistance` 129.0, `returnType` 1, `mixerNum` 1, `mixerID_0` 1, `NoHDR` 1 |
| Volume / pitch | 1.0 / −0.146 |
| Effects on the event | FMOD Lowpass Simple, FMOD Flange; the bank defines a `(distance)` parameter |

- **The engine reads `PlayDistance` and `StopDistance` by name** when it loads a sound bank
  (`0xFA5458`). Per event it fills a 0x20-byte record: `+0` PlayDistance (200.0 when the
  event and its group both lack it), `+4` StopDistance, `+8` and `+0xC` FMOD event
  properties read by index (14 and 35), `+0x10` returnType, `+0x14` NoHDR.
- **The cutoff, found.** Each frame `0xF9EF48` (per playing sound) takes up to 4 listener
  positions (sound manager `0xF926F4()` `+0x420`: count at `+0x240`, slots of 0x70 bytes
  from `+0x80`, position at slot `+0x30..+0x38`), computes the distance from the sound
  object's position (`+0x10`, via vtable slot 22 `0xFABB60`, a plain 3D Euclidean distance)
  to each, and keeps the **minimum** `d`. It passes `d` to `0xFA2FF8`, which reads the event's
  record (`this+0x138`):
  - not muted and `StopDistance < d` → calls the sound's vtable `+0x3C` and sets the muted
    flag;
  - muted and `d ≤ StopDistance` → clears the flag and resumes;
  - muted and still `d > StopDistance` → calls `+0x3C` again.

  For the bell, StopDistance is 129. **The client mutes the bell whenever the nearest listener
  is more than 129 units from the sound's position, and plays it at 129 or closer.** Where
  `+0` PlayDistance is used is not yet found; for the bell both are 129, so it does not
  change the result. Inside 129, loudness follows FMOD's custom rolloff curve (not yet
  parsed).
- **The listener slots are filled outside the sound module;** the writer was not found. They
  are taken to be the camera.
- **The sound's position is not fixed:** for a sphere region it moves with the listener
  ("The emitter", below).

### The emitter

One MSB region per belfry carries the bell (decoded from the EDGE-compressed `.msb`):

| | Position | Shape | Sound | Region id |
|---|---|---|---|---|
| Luna (`m10_16_00_00.msb`) | (−176.736, 23.205, 510.902) | sphere r = 60 | 9601111 | 12000 |
| Sol (`m10_19_00_00.msb`) | (−814, 216, 645) | sphere r = 350 | 9601111 | 10010 |

`131201(region)` starts every sound instance registered under the region id
(`0x931840`); each map has only one. The instance is built by `0x9314AC` from the region's
shape byte: shape 0 (point) → mode 0, a fixed point at `+0x1C..+0x24`; **shape 2 (sphere) →
mode 1**, the vector `(x, y, z, radius)` from `0x9060B8`; shape 5 (box) → mode 2. Both bell
regions are shape 2.

For mode 1, `0x931210` → `0xC3C704` creates a 0x110-byte sphere source (`0xFACDF4`,
vtable `0x1CC06C8`) holding the sphere at `+0xC0`. Its distance method (vtable slot 22,
`0xFACAF4`, the one `0xF9EF48` calls) first runs `0xFAC7AC` with the listener position P:

- **P inside** (`|P−C|² < r²`): the emitter (`+0xD0`) is set to P, so the distance is 0.
- **P outside**: `0xE1FF28` intersects the segment P→C with the sphere. The hit point, the
  point of the surface nearest P, becomes the emitter, so the distance is `|P−C| − r`.

**The bell is heard when `max(0, |P−C| − r) ≤ 129`, i.e. `|P−C| ≤ r + 129`:**

| | Centre C | r | Audible to |
|---|---|---|---|
| Luna | (−176.736, 23.205, 510.902) | 60 | 189 |
| Sol | (−814, 216, 645) | 350 | 479 |

All of it is float32 on the client; at the edge the server's float64 result can differ only
in the last bits, far below the camera offset.

### Listener

The listener is believed to be the camera. The server only receives the character's
position (`PlayerLocation.position` in every status heartbeat), so a server-side rule has to
use the character's position and accept the camera offset as error.

### How it was read

Scratch tools (not in the repo): an ESD parser for the PS3 big-endian short format, a
decoder for the command-id switch, and FEV readers for the 4.45 `LGCY` event records and
`STRR` string table. Event records start `flags(8), STRR name index, GUID, volume`; user
properties are `count`, then `length-prefixed name, type (0 int, 1 float, 2 string), value`.
The xoreos FEV1 reader was the guide to the record shape.

---

## FromSoftware's toll on the wire

Captured from FromSoftware's live server, 2026-08-07 (decryption: `tasks/pc-capture-decryption.md`).
Two Belfry Luna tolls reached a client that was in no session with the ringing host, byte for byte
identical:

```
s2c  ...0000 0320                 push wrapper opcode
     ffffffff
     08 ef07        field 1 = 1007 = 0x03EF   push id
     10 a8e8c501    field 2 = 3241000         the REPORTING HOST's player id
     18 808fec04    field 3 = 10160000        Belfry Luna, the ringing map
     22 00          field 4 = empty
```

- **FromSoftware sends `0x03EF`.** It is not dead code.
- **Field 3 is the map; field 2 is the reporting host's player id.** `broadcastBellToll` sends this
  layout (`bell.go:397-402`). Across all 27 tolls in the corpus, 10 of 10 Luna tolls carry
  `10160000`, 17 of 17 Sol tolls carry `10190000`, and field 4 is empty in all 27
  (`tasks/unknown-fields.md` §3).
- **Field 2 is the host of the world the bell rang in** — not the player who pulled the lever, not
  the recipient. Evidence: a Bell Keeper visitor push (`0x3CC`) put the capturing client into host
  **2350487**'s world at map **10160000**, and the toll that followed carried `f2=2350487
  f3=10160000`; the recipient's own id was 3473926.
- **Pushes ride the wrapper opcode `0x0320`**, with the real push id in protobuf field 1. An opcode
  table keyed on the message header mislabels every push.
- **Delivery is not scoped to the fight.** The listening client's session held three pushes — one
  `0x038C` and the two tolls — and no `0x3CC`, so it was never in that host's world.

### The region filter

**Current rule** (`bell.go:313-354`): each belfry's toll goes only to players whose area is that
belfry's map.

```
10160000 Belfry Luna -> {10160000}   Belfry Luna + Servants' Quarters (one area id)
10190000 Belfry Sol  -> {10190000}   Iron Keep, which contains Belfry Sol
```

- The reporting host is excluded (`bell.go:433`).
- A player who has not yet reported a position is not sent to: a false positive rings the wrong
  bell where players hear it; a false negative costs one person one toll.
- The area filter `bellRegions` is the `region` mode of `DSO_BELL_BROADCAST`. Its
  `DSO_BELL_REGION_<mapid>` override was removed on 2026-12-21.

Rejected alternatives:

- **No filter** rings the wrong bell: on PS3 with filtering off, a player in Iron Keep heard Belfry
  Sol's bell from a toll carrying Belfry Luna's map (`bell.go:436-442`).
- **Lost Bastille (`10140000`) in Belfry Luna's region** is unsupported: the first-batch listener
  recorded as being "in Lost Bastille" was at the Servants' Quarters bonfire, which reports
  `10160000`, and no client was ever in `10140000` (see "`10140000` REMOVED" above;
  `bellregion_test.go:24-35`).

### `0x03EE` is sent by the host

The host's client sends `0x03EE` after it dies and the lever is pulled (top of this file). The first
batch (nine sessions, 5,594 messages) holds four tolls and no `0x03EE` because neither captured
client was a host in a belfry: the VM was always the summoned Bell Keeper. Its VMrun2 messages
849-858 are the Bell Keeper's kill (`0x03ED`), the toll naming that host, then
`RequestNotifyLeaveSession`. Batches 2 and 3 hold six rings, each from the host's client
(`tasks/invasion-timeline.md` §4, `tasks/unknown-fields.md` §1). `broadcastBellToll` is driven by
`handleNotifyRingBell` (`bell.go:164`), which matches both the PC captures and the PS3 behaviour.

### `0x3CC` (972) is the Bell Keeper visitor push

Seen seven times across the two first-batch VM sessions, always at a belfry:

```
f1 push id (972)      f2 host player id      f3 host Steam id, ASCII hex
f4 player data blob   f5 = 1                 f6 map id      f7 cell id
```

That is `PushMessageId, PlayerId, PlayerPsnId, PlayerStruct, Type, OnlineAreaId, CellId`, the
server's `PushRequestVisit` field for field. All seven carried `f6=10160000 f7=101630` (Belfry Luna)
or `f6=10190000 f7=101910` (Belfry Sol). `f6`/`f7` are the **recipient's** own registered area and
cell, not the belfry the invader is summoned to (52 of 52, `tasks/invasion-timeline.md` §1.6).

### `0x038C` is live

FromSoftware sends `0x038C PlayerInfoUploadConfigPushMessage` with a long element-id list. It is
upload scheduling and is not implemented as a feature (`tasks/majula-event-chest.md`).

### Passive capture cannot read the traffic

A 680 MB capture against FromSoftware's live DS2 SOTFS servers (2026-08-06) is unreadable: the
login/auth phase fell in a 369-second gap between files, and the CWC key travels client->server under
RSA-OAEP to FromSoftware's public key, so it is not recoverable from the wire. 2.4 MB of ciphertext
measures 7.9999 bits/byte. The envelope decode is correct. Reading the traffic requires the key from
the running client: `tools/keydump`, `dsotool verifykey`, `dsotool decodecap`
(`tasks/pc-capture-decryption.md`). The PC game service is on UDP `:50000` or `:50001`, not
`:50010` or `:50031`.

### Unknown

- **Region width beyond the two belfry maps.** Sinner's Rise (`10170000`) plays a bell for an
  unfiltered synthetic toll; no captured client was there when a real bell rang. The 2026-12-21 partial walk heard the toll in Lost Bastille (activity area `101670`, which reports area `10160000`) and not in Forest of Fallen Giants (`10100000`). Next: derive each belfry's audible areas from the client binary, then set `bellRegions` per bell.
- **Two same-zone silences** in the first batch (09:12:16, 09:47:24), above.
- **Whether the covenant matters.** No observation bears on it.
- **Which native code starts the bell event** when the toll flag is set, and whether the flag
  is reset on map load ("Who can hear it", above).
- **Where `PlayDistance` is used.** The mute cutoff (`0xFA2FF8`, StopDistance) is found; for
  the bell both are 129, so the rule does not depend on it.

### Settings

From `dso.env.example`:

```
DSO_BELL_BROADCAST=distance   who is sent a toll: distance (default), region, everyone or disabled
DSO_BELL_TEST_SECONDS=0       synthetic toll interval in seconds; 0 = off
DSO_BELL_TEST_BELFRY=luna     bell the synthetic toll rings: luna or sol
```

Real rings and the synthetic toll use the same recipient rule (`bellRecipient`,
`bellrange.go`). With `distance`, a player is sent a toll when their last reported position is
within the bell sphere's radius + 129 of its centre (Luna 189, Sol 479). The area is not
checked. A player with no position yet is not sent it. With `region`, a player is sent a toll
when their area is the belfry's map (`bellRegions`: Luna 10160000, Sol 10190000); position is
not checked, and an unknown area (0) is not sent to. With
`everyone`, every connected player is sent it, which is the old unfiltered test. `disabled`
sends no tolls.

---

## How this was found

Four theories about the trigger were proposed and falsified by live testing before the right
one: ghost replay, a first-ring one-shot, an active-session guard, and host death alone. The
decompilation was right about everything it could see and wrong twice about things it could
not — it declared the receive path dead because a store to `manager+0x80` was encoded as
`stw rS,0(rA)` after an `lwzu` advanced the base, so every search keyed on the displacement
missed it.

The pattern that worked: static analysis to find **where** to look, a breakpoint to read what
static analysis structurally cannot, and live play to decide which explanation survives.
