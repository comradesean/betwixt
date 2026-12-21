# The belfry bell — what is settled, and the one thing that is not

> **This file is about the BELL TOLL — who hears a bell that has been rung.** It is not about the
> Bell Keeper covenant, which is a different feature with a confusingly similar name: that is the
> auto-summon that pulls a grey spirit into a trespasser's world, and it lives in
> `docs/features.md` §6. This file's filter works on **area** ids (`bellRegions`, `telemetry.go`);
> the covenant's works on **cell** ids (`bellKeeperCells`, `matchmaking.go`). Conflating the two
> has already caused one wrong change.

**Status: working end to end, but one design decision rests on inference rather than
evidence.** Everything below marked CONFIRMED was either observed on the wire, read out of
the executable, or verified in game. The OPEN section is the part we should not pretend to
know.

---

## THE RING AND THE TOLL, BOTH SIDES CAPTURED (2026-08-07, second capture batch)

The second batch has **279 minutes of two machines recording FromSoftware's live server at once**,
and — for the first time — `0x03EE`, the ring itself. Eight distinct bell events, three rung by a
machine we were capturing. Machine identities come from the login response, not assumption:
**LOCAL = 2910025, VM = 3473926**.

### CONFIRMED — `0x03EE` is sent by the HOST, after they die

Not by whoever pulls the lever. All three captured bells that follow a death come from the player
who was **invaded** and **killed**, seconds later. Who *heard* it varies, and the distinction
matters — the rule is not "the killer hears it", it is "everyone in range except the host who sent
it":

```
18:21:33  SELF-INVASION. Our VM was the phantom in our LOCAL's world and killed it.
          18:21:39  LOCAL (host) sends 0x03EE.  VM, the killer, hears it.  LOCAL does not.

22:15:29  VM killed by an UNOBSERVED THIRD PARTY in VM's own world.
          22:15:43  VM (host) sends 0x03EE.  LOCAL hears it as an unrelated
                    BYSTANDER — LOCAL was not in that session at all.

22:54:08  LOCAL, as phantom, killed a third-party host.
          22:54:20  that host (3161263) REPORTS it.  LOCAL, who pulled the lever, hears it.
```

**Only the first is a self-invasion**, and it is the only session in this batch where both machines
were in the same world at a kill — 1 of 10 kills, 6 of 16 times we were invaded. The other two
cases involve third parties whose side was never captured, so they are single-ended.

Roles are read from the traffic, not assumed: `0x03E8 NotifyJoinGuestPlayer` means a guest entered
*my* world, so I am the host and I was invaded; `0x03EA NotifyJoinSession` means I entered someone
else's, so I am the phantom and I invaded.

**Nobody in this exchange is "the ringer" in the sense the field name suggests.** The INVADER
pulls the lever. The HOST's client is authoritative for its own world, so it is the one that
*reports* the ring with `0x03EE`, and `0x03EF` field 2 carries that reporting host's id. The
exclusion rule is therefore: the **reporting host** does not get the toll back. The invader who
actually rang it does — they are in the area like everyone else. Our `telemetry.go` excludes `from.playerID`, which is the sender of `0x03EE` — the same
player — so the behaviour matches, but the reason is not the one the code comment implies.

**A bell follows a kill only sometimes: 2 of 10.** Separated by role, out of 30 outcomes:

| role | outcome | n | followed by a bell |
|---|---|---|---|
| phantom (I invaded) | killed the host | 10 | **2** |
| phantom | died | 10 | 0 |
| host (I was invaded) | died | 10 | **2** (the same two, from the other side) |

**The player's account resolves this: the target often runs.** A successful kill frequently happens
far from the belfry, because the trespasser flees and the fight follows them, and the session ends
before the invader can get back to the lever. A kill is not a bell, and there is no missing
mechanism — the ratio is behavioural.

That is consistent with everything measurable here: the four kills that did produce a bell are
followed by the toll within 9.7-18.1 s, i.e. the lever was right there, while several silent kills
land at the very end of a session. It is not falsifiable from the wire, since nothing is sent
between the kill and the `0x03EE`.

Two alternatives were tested against the corpus first and both are refuted, which is what left the
behavioural explanation standing — so two alternatives were tested against the corpus and **both are
refuted**:

- **"Those were a different covenant."** No. Every visitor push in the batch is mode 1: `0x03CC`
  visit x41, `0x03CD` reject x1, `0x03CE` remove x13, and not a single Blue Sentinel (`0x03C9`-`CB`)
  or Rat (`0x03CF`-`D1`). All 426 `RequestGetVisitorList` requests carry type `BellKeepers`. Every
  one of the ten kills was preceded by a Bell Keeper visit push 45-170s earlier.
- **"The bell was already rung in that world."** No. Seven of the ten were the FIRST invasion of
  that host, and six of those seven were silent. The one host invaded repeatedly (3428695, three
  times) produced no bell even on the first.

So the difference is not the covenant and not a per-world cooldown. What remains is whether the
lever was actually pulled, which the protocol cannot see: nothing is sent between the kill and the
`0x03EE`, and a lever that is never touched looks exactly like one that is.

Incidentally this confirms field 2 of the visit push is the **host** player id — the self-invasion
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

**THE DELIBERATE TEST, 2026-08-08 04:39:42 — the cleanest case in the corpus.** The player parked
the listening client at the **Servants' Quarters bonfire in Lost Bastille**, then died on the other
client in Iron Keep and let the invader pull the lever:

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

> **Method note, because this event was nearly missed.** Every analysis here keyed on `0x03EF`, the
> toll. An event where the toll is delivered to NOBODY does not appear in a toll-keyed query at all
> — it exists only as a `0x03EE` with no answer. Cross-check the rings against the tolls, not just
> the tolls.

**Six for six: a player standing in Lost Bastille / Belfry Luna never hears an Iron Keep/Sol bell.** The
controls are in the same table — the same machine, minutes apart, hears Sol bells whenever it is
standing in Sol. On 2026-08-08 the VM sat in Luna through four consecutive Sol rings (23:28:57,
00:22:55, 00:27:07, 01:10:08) and heard none of them, its position unchanged at
`(−184.4, 7.2, 534.0)` across the whole run; it then moved to Sol and heard the next two
(02:00:12, 02:06:05).

`bellRegions` in `telemetry.go` is therefore right where it has been tested: a Luna toll must not
reach Sol, and vice versa. **Area `10160000` contains Servants' Quarters as well as Belfry Luna** — the parked listener at
`(-184.4, 7.2, 534)` is at the Servants' Quarters bonfire, identified by the player, and it reports
`10160000`. So an earlier reading here that "no player was ever in Lost Bastille" was wrong: it came
from assuming `10140000` was Lost Bastille and `10160000` was only the belfry. The listener was in
Lost Bastille for essentially the whole corpus.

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

Run on our own server, where a synthetic toll can be fired on a timer with nobody dying: the test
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

**Which means our filter may now be too NARROW, not too wide.** `bellRegions` sends each toll to one
map only, so a player in Sinner's Rise gets nothing from us — while the client would plainly have
played something. Whether FromSoftware sent it there is still unknown, and the PC captures cannot
say: no client was ever in `10170000` when a bell rang.

The remaining cheap experiment is the rest of that walk — Lost Bastille proper, Majula, Iron Keep's
lower reaches — with the toll running, to get the complete client-side set. That sizes every region
at once and costs one login.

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

Raised from play: invading a Russian host, the bell did not ring for the listening client. Worth
testing, and the mechanism to test it turned out to be sitting in the pcaps unused.

**DS2 sessions are PEER TO PEER, and the invaded host's IP is in every capture.** We had only ever
parsed the two FromSoftware ports. Every invasion has a heavy UDP flow to one peer whose lifetime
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
| ours | 2 | 0 |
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

**Incidentally the same data shows DS2's matchmaking was genuinely global** — hosts in IT, DE, PL,
BR, TR and US inside a few hours of belfry play from one US client.

**The two silences are treated as OUTLIERS from here on.** Both are in the first batch (09:12:16,
09:47:24); every same-zone case in batches 2 and 3 was heard. Two candidate causes were raised from
play — server congestion, and the player having set cross-region play to unrestricted to get more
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
every invasion against the value we were sending at the time:

| our `disable_cross_region_play` | US hosts invaded | non-US hosts invaded |
|---|---|---|
| **1** | 15 | **39** |
| 0 | 4 | 2 |

**With the flag at 1 we were matched into 14 different countries** — FR, CN, IT, RU, JP, DE, PL, UA,
SE, DZ, AT, BR, TR, GB — so whatever field 8 means, **1 is not a restriction that FromSoftware
honoured**. The reference schema's name is the original author's guess and should be treated as one.
The `f8 = 0` sample is only six invasions and settles nothing on its own.



### The evidence behind it, and what is still unmeasured

> **Two earlier claims in this file were wrong and are withdrawn.** The first said FromSoftware
> filtered, on four pushes the two machines shared none of — weak reasoning that happened to point
> the right way. The second said tolls **cross** belfries, "confirmed". That came from taking the
> *nearest* status fix to each bell instead of bracketing it, and it does not survive the check.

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

The case I had called proof of crossing was 22:15:43: LOCAL's nearest fix was Sol, 75s *after* the
bell — but the fix *before* it says Luna, and the reporting host moved to Sol in the same window, so both
players were plainly in Luna at the ring and travelled together afterwards. Using the nearest fix
rather than the bracket inverted the answer.

**18:32:48 is positive evidence for the filter**, and the only such case here: a Sol bell, with the
VM sitting in Luna throughout, and the VM did not receive it.

**What is still not established** is the *width* of the region. `bellRegions` sends a Luna toll to
Lost Bastille as well, on a first-batch observation of a player in m10_14 receiving one. Nothing in
this batch tests that, because every player in it was in a belfry.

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
  prompt does not exist before that. Confirmed by the player who did it, and it explains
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

That consumer takes the payload pointer and its size as arguments and **never references
either**, verified across the whole function in both builds. Its entire effect is:

```
this->0x10 = 1        // a boolean latch
```

A per-frame poll does TestAndClear and forwards it; the script in the loaded map asks
`IsBellRung()`. **So every field of the push is inert on PS3.** Field 1 is not read by the
handler, fields 2, 3 and 4 are not read by the consumer.

Tested rather than assumed: field 3 was set to Belfry Luna's cell (`101640`) instead of the
literal `0`, and nothing changed.

## Consequences worth remembering

- **The latch is a boolean, not a counter.** Several rings arriving between script polls
  collapse into a single toll.
- **The client cannot tell which bell rang.** Proven: with server-side filtering disabled, a
  player in Iron Keep heard **Belfry Sol's** bell while the toll carried Belfry Luna's map
  and cell. Whichever belfry map is loaded plays its own bell.
- **The client's own packet is sufficient to identify the bell.** The two belfries are in
  different maps (Luna `10160000`, Sol `10190000`), one belfry each, so the map id in
  `0x03EE` is unambiguous. No finer location is needed.

---

## ANSWERED: FromSoftware did NOT filter to the ringing bell's map

**Settled 2026-08-07 by reading a live push off FromSoftware's own server.** See
`tasks/pc-capture-decryption.md` for how the traffic was decrypted.

Two bells were rung in Belfry Luna by a second account. The listening client — standing in **Lost
Bastille (m10_14)**, not in either belfry — received both. Byte for byte, twice, identically:

```
s2c  ...0000 0320                 push wrapper opcode
     ffffffff
     08 ef07        field 1 = 1007 = 0x03EF   push id
     10 a8e8c501    field 2 = 3241000         the RINGER'S player id
     18 808fec04    field 3 = 10160000        Belfry Luna, the ringing map
     22 00          field 4 = empty
```

### What this establishes

- **`0x03EF` is real and FromSoftware sent it.** Not dead code, not a guess from the PS3 binary.
- **The field layout, which we had backwards.** Field 3 carries the map; field 2 is a
  server-assigned **player id**, not a map. Corrected in `broadcastBellToll`.
- **Field 2 is the HOST of the world the bell rang in** — the client that REPORTED the ring, not
  the player who pulled the lever, and not the recipient. This file
  said first. A second pair of captures settled it inside one session: a Bell Keeper visitor push
  (`0x3CC`) invited that client into host **2350487**'s world at map **10160000**, and the bell toll
  that followed carried `f2=2350487 f3=10160000`. Same host, same map. The receiving client's own id
  was 3473926, so it is not the recipient's either.
- **Pushes ride a wrapper opcode `0x0320`**, with the real push id in protobuf field 1. That is why
  an opcode table keyed on the message header mislabels every push.
- **The map filter was wrong.** A listener in `m10_14` received a toll for `m10_16`. Our filter
  dropped exactly that case, silencing a bell the real server delivered. Removed.

### The reasoning that was sound and still wrong

The filter existed because the client never reads the message body — it sets a boolean latch, and
whichever belfry map is loaded plays its own bell. So the server is the only place the decision
*can* be made, therefore FromSoftware must have made it there. Every step of that is true except the
conclusion. Worth keeping as a reminder that "it must have been done this way" survives right up
until someone reads the wire.

### The rule is REGIONAL, not per-map

The toll reaches the belfry's surrounding region, not just the belfry map:

- **Belfry Luna -> Lost Bastille.** Confirmed on the wire: the listening client was in Lost Bastille
  (`m10_14`) and received a toll carrying `10160000`.
- **Belfry Sol -> Iron Keep.** Reported from play by the person running these tests. A fourth toll,
  in a later session, carried `f3=10190000` (Sol) to a client reporting Sol-side areas — consistent
  with the regional model, though it does not discriminate further.

It is also not scoped to the fight. The listening client received a toll for a world it had no part
in — its whole session contained three pushes, one `0x038C` and the two bells, with **no `0x3CC`**,
so it was never summoned into that host's world. It got a bell for a stranger's fight.

**Exact boundaries are UNKNOWN.** How far each region extends, and how finely the game partitions
areas for this purpose, is not established by anything here. Do not guess at it in this file.

**Whether the covenant matters is UNTESTED.** No observation here bears on it either way.

### Both previous implementations were wrong, in opposite directions

1. **Filter to the ringing bell's map exactly.** Too narrow. The capture shows a Lost Bastille
   listener receiving a Luna toll; this dropped it.
2. **No filter at all.** Too wide, and worse — it reintroduces the **wrong bell**. The client cannot
   tell which bell rang, so a Luna toll delivered to someone standing in Belfry Sol makes them hear
   SOL. Observed on PS3 with filtering off: a player in Iron Keep heard Belfry Sol's bell from a
   toll carrying Belfry Luna's map. A missing packet is invisible; a bell ringing in the wrong
   belfry is not.

Now: a **regional** filter, `bellRegions` in `internal/server/game/telemetry.go`, holding only what
is established.

```
10160000 Belfry Luna -> {10160000, 10140000}   Lost Bastille CONFIRMED on the wire
10190000 Belfry Sol  -> {10190000}             Iron Keep reported from play, map id NOT established
```

**Iron Keep's map id is the missing piece.** It is deliberately absent rather than guessed. Fill it
without a rebuild via `DSO_BELL_REGION_10190000=10190000,<ironkeep>`.

An unknown listener area (profile not yet received) is **not** sent to. That is a reversal of the old
fail-open behaviour, and deliberate: a false positive rings the wrong bell where players can hear it,
a false negative costs one person one toll.

Until then we send to everyone, because an extra small packet is a cheaper mistake than a bell that
should have rung and did not.

### `0x03EE` is absent from every capture — because we never played the role that sends it

**Across nine decrypted sessions, ~4,700 messages, there is not one `0x03EE`.** Not from the client
that rang, not from either machine. Meanwhile four `0x03EF` tolls were received.

The sequence that explains it, from the VM's own session (`corpus/`, VMrun2 messages 849-858):

```
849  c2s  RequestNotifyKillPlayer (0x03ED)   the Bell Keeper kills the host
855  s2c  PUSH 0x03EF                        toll, f2 = that host's player id
858  c2s  RequestNotifyLeaveSession
```

No ring message between them. The server produced the toll from the kill.

On **PS3** the lever demonstrably sends `0x03EE` — confirmed live, `08 <varint mapid> 12 00` on the
wire. Nothing here contradicts that; these captures simply never include the sending side.

**The likely explanation: `0x03EE` is sent by the HOST, and neither captured client was ever a host
in a belfry.** The VM was always the summoned Bell Keeper; the local client was never in that role
either. So neither would ever send one, and its absence says nothing about whether the message is
used.

That also explains field 2 without any extra machinery: the toll carries the **host's** player id
because the server is relaying the id of whoever sent the ring. `f2=2350487 f3=10160000` is the host
of the world, which is exactly what a relayed sender id looks like.

I first read the absence as "the server derives the toll from the kill". That was an inference built
on a gap in the evidence, and the simpler reading — we never occupied the role that sends it — fits
better and needs nothing invented.

**To settle it:** capture from a client that is the HOST in a belfry when the bell rings. That side
has never been recorded.

Consequence for us: none yet. `broadcastBellToll` is driven by `handleNotifyRingBell`, which matches
the PS3 behaviour we observed directly.

### `0x3CC` (972) is the Bell Keeper visitor push, and OUR LAYOUT IS RIGHT

Seen seven times across the two VM sessions, always at a belfry:

```
f1 push id (972)      f2 host player id      f3 host Steam id, ASCII hex
f4 player data blob   f5 = 1                 f6 map id      f7 cell id
```

That is `PushMessageId, PlayerId, PlayerPsnId, PlayerStruct, Type, OnlineAreaId, CellId` — the exact
shape of our `PushRequestVisit`, confirmed against live traffic rather than inferred. All seven
carried `f6=10160000 f7=101630` (Belfry Luna) or `f6=10190000 f7=101910` (Belfry Sol), which also
confirms our belfry cell ids.

### Also seen in the same capture

`0x038C PlayerInfoUploadConfigPushMessage` is genuinely sent by FromSoftware, carrying a long
element-id list. We had concluded it was upload scheduling and deliberately left it unimplemented;
that reading stands, and it is now known to be live rather than vestigial.

---

## Superseded: the original open question

## OPEN: did FromSoftware's server filter, and how?

**This is the part we do not know, and the current implementation guesses.**

We currently send `0x03EF` only to players whose area matches the ringing bell's map,
failing open when a player's location is unknown. The reasoning was: the client cannot
distinguish bells, so the only place the decision *can* be made is the server, therefore
FromSoft must have made it there.

That is plausible and it is not evidence. It is exactly the kind of "must have been"
reasoning that has been wrong repeatedly on this project.

### A PC capture was tried, and CANNOT settle it (2026-08-06)

680 MB captured against FromSoftware's live DS2 SOTFS servers. **Result: inconclusive, and no further
analysis of those files will change that.** Two independent blockers:

- **The login/auth phase was not captured.** A 369-second gap between files swallowed the whole
  handshake. Zero Frpg2 packet-header signatures across 441,902 TCP segments with payload, and the
  first captured game datagram is mid-session (`packet_type = 0x00`, no connection prefix).
- **The key is unrecoverable even with it.** `RequestHandshake` carries the 16-byte CWC key
  **client->server under RSA-OAEP** to FromSoftware's public key (2048-bit, e=3, at file offset
  `0x10D3940` in `DarkSoulsII.exe`). Only their private key reverses it; e=3 buys nothing because
  OAEP is randomized and fills the modulus. Both directions switch to CWC *before* the game key is
  derived, so it is never in the clear. The one readable direction, server->client X9.31, carries
  only the auth server's address.

The envelope decode is CONFIRMED working — all 4,773 client->server datagrams carry the same
cleartext 8-byte auth token and the framing matches `docs/proto-kaitai/pc/**/frpg2_game_*.ksy` — so the
transport read is right and only the payload is closed. 2.4 MB of ciphertext at 7.9999 bits/byte,
zero `F5 02` magic, zero occurrences of the bell payload or either belfry map id.

**The player's own bell ring is in there and could not be located either.** That is the positive
control failing, which makes this inconclusive rather than a negative — exactly the distinction this
file exists to keep straight.

Corrections from the capture: the PC game service is on UDP **`:50000`**, not `:50010` or `:50031`.

Settling it this way needs client-side key extraction — hooking the CWC cipher construction or
reading the 16-byte key from process memory at session start — paired with a capture started
*before* the game launches. Tooling is ready for that:
`scratchpad/pccap/pcapng.py` (dependency-free dissector) and `decode_game.py` (envelope decoder,
takes `--key`).

### What would settle it

**The discriminating question: did anyone in retail DS2 ever hear a belfry bell while
nowhere near a belfry?** That is only possible with no server filter.

- If yes → FromSoft broadcast more widely than we do, and our filter is wrong.
- If no → filtering is right, though the exact predicate (same map? same area? some
  radius?) is still unknown.

Community reports of hearing bells "mysteriously, without being invaded" do **not**
discriminate: a Luna ring reaching a Lost Bastille player is consistent with both.

### Other unknowns in the same area

- **Whether the polling script uses map or bell identity from its own local state.** That
  lives in the event-script data, not the executable, so the decompilation cannot reach it.
  It is the only remaining place a Luna/Sol distinction could hide.
- **A Sol ring has never been captured.** That it carries `10190000` is inference from the
  generic map-id helper the decomp traced — well-founded, unobserved.
- **Fields 3 and 4 have no known meaning.** They are inert on PS3, so this only matters for
  a PC client or some future consumer. Field 2 is kept as that map id on the same
  grounds.

### Current settings

```
DSO_BELL_BROADCAST=1        relay on
DSO_BELL_TEST_SECONDS=45    synthetic toll, TURN OFF when not testing
```

The synthetic toll broadcasts to **everyone** regardless of location, deliberately — that is
what made the client's behaviour observable, and adding the filter there would destroy the
experiment. The real relay is filtered.

---

## How this was found, worth keeping

Four theories about the trigger were proposed and falsified by live testing before the right
one: ghost replay, a first-ring one-shot, an active-session guard, and host death alone. The
decompilation was right about everything it could see and wrong twice about things it could
not — it declared the receive path dead because a store to `manager+0x80` was encoded as
`stw rS,0(rA)` after an `lwzu` advanced the base, so every search keyed on the displacement
missed it.

The pattern that worked: static analysis to find **where** to look, a breakpoint to read what
static analysis structurally cannot, and live play to decide which explanation survives.
