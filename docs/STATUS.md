# Status

Where the project is, what is proven versus assumed, and what is next.
`RECOVERED_PLAN.md` is the original Milestone 1 plan (2026-08-04, commit dc7dbc9); this file is the
current account.

## Headline

Two real Dark Souls 2 PS3 clients on separate machines play together against this server, and
every named multiplayer mode has an implementation.

They see each other's blood messages, rate them and receive live notifications, summon
signs broker host-to-summoner, and invasions work end to end: one client invaded the other.

Login, the four-stage auth handshake, and the reliable-UDP game session all work end to end
against retail hardware under RPCS3. That clears **M1** and its stretch goal **CP4** as defined
in `RECOVERED_PLAN.md`: the milestone was "a real DS2 client under RPCS3 completes login + auth
and receives a well-formed `Frpg2GameServerInfo`", with reaching the UDP boot `player_id` as the
stretch.

## What works, and how well it is proven

| Area | State | Evidence |
|---|---|---|
| Login service (TCP) | Working | Byte-verified; the PS3 all-varint reply reaches a second machine |
| Auth handshake, 4 stages (TCP) | Working | Byte-verified |
| AES-CWC cipher | Working | Tag matches the console byte-for-byte |
| `Frpg2GameServerInfo` (56-byte PS3 struct) | Working | Client opens its UDP session |
| Reliable-UDP session | Working | Established with real clients |
| Boot: login → announcements → character slot | Working | Clients reach in-game |
| Server→client pushes | Working | Rating notification delivered live in game |
| Blood messages (6 opcodes) | Working | Placed, listed, rated cross-client, persisted |
| Bloodstains (3 opcodes) | Working | In-game, memory-only |
| Ghosts (create, list) | Working | In-game, memory-only |
| Summon signs (6 opcodes) | Working | Brokering confirmed host↔summoner |
| Invasions (3 opcodes + relay) | Working | A real invasion completed between two clients |
| Client-to-client relay (`0x0320`) | Working | Carries the host's "allow" back to the invader |
| World death counter (4 opcodes) | Working | Counts live in-game; persists across restarts |
| Management text push (`0x0389`) | Working | Renders as the post-login banner, upper left |
| HTTP bootstrap (manifest + payload) | Working | Both files served and length-verified live |
| Mirror Knight (7 opcodes) | Working | Two full fights completed live, both outcomes |
| Reliable-UDP under load | Working | 3-minute fight, no stalls; NACK-driven retransmit |
| Covenant auto-summons (3 opcodes) | Working | Bell Keeper summon confirmed live, push id `0x03CC` |
| Duelling arenas (6 opcodes) | Working | A full duel completed at Undead Purgatory |
| Champion's Tablet ranking (4 opcodes) | Working | Opening the tablet sends `0x03F8`, `0x03F5` and `0x03F4`, all answered; the stored entry (written in 2026-08) is listed and Confirm opens its Player Info (2026-12-21). Registration was not re-tested on 2026-12-21. Profile hangs on RPCS3's NP stubs |
| Keepalive + bandwidth (4 opcodes) | Implemented | `ServerPing` is answered |
| Telemetry notifies (8 opcodes) | Implemented | Kill/purchase counters persisted |
| Serving calibrations | Working | Client applied served regulation_0107 and 0113; stored copy matches byte for byte |
| Reading FromSoftware's live servers | Working | Session keys extracted from the PC client; 25,851 messages in 49 buckets from 79 captures in three batches, every response paired to its request; 39 placeholder fields identified (`tasks/live-capture-corpus.md`) |
| Live regulation push (`0x038B`) | Working | Replaces a param or FMG in the running client, applied next frame, no restart. The three login pushes (obelisk text, chest lot, chest arm) all apply in one login, 2 s apart; a schedule boundary re-pushes to a connected client without a relog (2026-12-21) |
| The Majula event chest | Working | Armed by a pushed `OnlineEventParam`; scheduled prizes, quantities and multi-item claims confirmed (2026-12-21); the pushed lot table matches the size of the client's calibration (commit 688a469) |
| The Majula obelisk | Working | Displays pushed text; the key is the bare `regulation.fmg`, found in live memory; a later push in the same session replaces the text |
| Invasion rejected push (`0x03BA`) | Working | Ends the invader's search at once with "Unable to find a world to invade" (forced by `DSO_DEBUG_FORCE_BREAKIN_REJECT`, 2026-12-21); a real host declining is untested |
| Belfry bell toll | Working | A toll does not cross between Luna and Sol (0 of 6). The client reads none of the message; the server's choice of recipients is the only filter. Reach beyond the belfry maps is open |
| Persistence (SQLite) | Working | Messages, counters, players, characters, rankings survive restart |
| Stable player ids | Working | Same PSN account keeps its id across restarts |
| Player status blob | Parsed | Persisted and parsed per-field (`matchmaking.go`); break-in and visitor lists filter on it; sign listings do not |

## What remains

66 opcodes are routed (`newRoutes`, `internal/server/game/boot.go:85`), plus the push blocks the server
sends. Every named multiplayer mode has an implementation. What remains:

- **Sign listings are unfiltered.** `matchmaking.go` parses the status blob per-field, and the break-in
  and visitor lists filter on soul-memory tier, pool and activity area; sign listings do not.
- **One push is never sent** — `0x038C` player-info config (upload scheduling only; deliberately not
  implemented as a feature, `tasks/remaining-opcodes.md` §B). `0x038B` drives the chest and the obelisk,
  and `0x03EF` carries the bell toll (`PushRequestNotifyRingBell`, push id 1007,
  `internal/server/game/bell.go`).
- **Four opcodes are unidentified** — `0x0387`, `0x0388`, `0x038A`, `0x0390`. All four are
  client→server and none has been observed from a PS3 client; `0x038C` is the best candidate for what
  enables them (`tasks/remaining-opcodes.md` §C).

All 33 push aliases are assigned by three formulas (BreakIn `0x3B9+4*mode+role`, Visitor
`0x3C9+3*mode+role`, QuickMatch `0x3E0+2*role+(1-mode)`); see `tasks/remaining-opcodes.md` §D and
`docs/protocol-map-ps3.md` §5.2.

Per-opcode detail is in `tasks/remaining-opcodes.md`; the prioritised plan is in
`tasks/remaining-features.md`; `docs/features.md` maps every opcode to what a player does in game.

**Authoring calibration payloads works.** The 256-byte RSA header is specified in
`docs/regulation-format.md`, with a verified reader/writer at `tools/calibration/calibration.py`. The
plaintext is `n - (header^3 mod n)`, not `header^3 mod n`; that sign convention is why OAEP, PKCS#1 v1.5
and constant-XOR decodings fail. Repacking calibration 0114 reproduces FromSoftware's own `SizeOrg`,
`SizeEnc` and `DIGEST` byte for byte. Delivering an authored payload also needs the client patched to
trust the signing key — `tools/rpcs3/dso.yml`, the calibration key at `0x189AB48` (v1.00) /
`0x1910670` (v1.10).

## Traps

**The published CWC test vectors are the wrong oracle.** `internal/crypto/cwc/testdata/cwc.1` produces
tags the game rejects; the game speaks the variant in the reference C implementation, so a green CP0
(`docs/RECOVERED_PLAN.md`) proves nothing about the console. The oracles are `TestConsoleCapture` (real
console bytes) and `TestGameVectors` (generated from the C build), both in
`internal/crypto/cwc/cwc_test.go`. The difference is byte order in the block load: the reference
byte-swaps `Z` but not the data block, so each 4-byte group is reversed relative to a plain big-endian
read. Ciphertext matches either way; only tags differ.

**The EBOOT holds two RSA keys and only one is the login key.** On v1.00, `0x17FB338` is the login
key (byte-identical to the PC one) and `0x189AB48` is the **calibration** key — it verifies the
`contents_NNNN.bin` header, loaded by the request builder at `0x01673D5C` from mini-TOC slot
`0x1CC27E8`. Independently corroborated: the UTF-16 `Patch.List.*` format strings sit immediately
after it in rodata. Patching the wrong one gives a client that connects but whose RSA block never
decrypts.

**A title update moves the keys and silently invalidates the patch.** RPCS3 patches are keyed by PPU
executable hash, so a launch-disc patch stops applying after an update with no emulator warning; the
server logs `decrypt: crypto/rsa: decryption error` and the game hangs on login. The keys themselves do
not change; only their addresses do (v1.10: login `0x186E100`, calibration `0x1910670`).
`tools/rpcs3/dso.yml` carries a block per version and documents how to add more.

**`Frpg2GameServerInfo` is 56 bytes on PS3, not the PC's 184.** The client checks the length with a
hard equality and, on mismatch, skips the entire struct copy silently — no error, no log — then binds
`0.0.0.0:0` and never sends. Symptom: auth completes and the client never opens its game session.

**The PC-derived protocol map is unsafe past auth.** `docs/protocol-map.md` is broader on message
payloads but wrong for PS3 in fourteen places. `docs/protocol-map-ps3.md` is decompilation-derived and
wins for PS3. Most dangerous divergence: BreakIn pushes are `0x03B9`–`0x03C8`, not the
`0x03FB`/`0x03FC`/`0x03FD` the PC map lists — values with no code at all in this client.

**The client dictates handler order.** It will not open other online UI while a request/response
message is unanswered; it silently retries instead. The Message menu appeared broken purely because an
unanswered `RequestCreateGhostData` was outstanding.

**A server restart invalidates every auth token.** The registry is in memory. A client that was in game keeps its old reliable-UDP connection and retransmits with the old token for about 42 s (backoff 0.4, 0.4, 0.8, 1.6 and 3.2 s, then every 5 s); the server rejects each datagram with `unknown or expired auth token`, logged at debug level. A login during that window completes login and auth and receives a new token, but the client sends no UDP with it, so no game session opens. The first login after the old retransmits stop opens the game session at once, from a new UDP port. After a restart, going online fails for about 45 s, and retrying before then does not help. A restart drops every client at once and, from the game, looks like a crash in whatever feature was running: one restart produced a false Mirror Knight bug report for a summon that had worked two minutes earlier. Before restarting, check the server log for peers active in the last minute and let them finish.

**The server runs natively on Windows.** Login (TCP 50011), auth (TCP 50000) and game (UDP 50010) bind `0.0.0.0` by default (`DSO_SERVER_BIND_ADDRESS`); the bootstrap HTTP service binds the advertise address on port 80. Windows Firewall must allow TCP 80, 50000 and 50011 and UDP 50010. Windows often holds UDP 53 itself (svchost, Internet Connection Sharing), so set `DSO_DNS=0` under RPCS3, which redirects the hostnames itself.

**Read the contents of a global out of live memory; do not chase pointers in the binary.** This
compiler reaches globals through anchor registers (`lwz r30,-29428(r2)`, then `lwz rX,-32668(r30)`),
and the image has several anchors, so a static search keyed on a displacement or on a pointer-pool
slot can land in an unrelated function. Static search did not find the obelisk's resource key; a
live-memory read found it in minutes. `tools/memscan` does both search and
`-read <addr> -base <host base>`; RPCS3 maps guest memory at host `0x300000000`, confirmed each run by
scanning for a string whose EBOOT vaddr is known.

**A string resident in memory is not proof of a key.** `text:/Text/English/regulation.fmg` is in
memory, but it is the load path; the repository keys on the basename, `regulation.fmg`, and the two sit
a few hundred bytes apart in one string pool. A key is proven only by walking the container that keys
on it — here, reproducing the client's hash (`h = c + h*137`, `A`-`Z` folded) and reading its bucket
(`tasks/regulation-push-038b.md`, "The obelisk key").

## Delivering a calibration, end to end

**This works.** A real client was moved from calibration 1.01 to 1.06 by the server's HTTP
bootstrap, and the copy it stored is byte-identical to the served `regulation_0107` (sha1
`1c672626`). The loop:

1. `DSO_CALIBRATION_VERSION=NNNN` answers the hardcoded `contents_0101.bin` request with that
   version's manifest.
2. The client reads the regulation filename out of the manifest and fetches it by name.
3. It stores the result in save data, **not** on `dev_hdd0`: slot `15USER.DAT` (1 MiB fixed),
   backed up to `115USER.DAT`. Format is an 8-byte header (u32 compressed size, u32 uncompressed
   size, both big-endian) followed by a raw zlib stream of the BND4.

Three behaviours make a working delivery look broken:

- **It only checks on a cold start from the dashboard**, or roughly every two hours online.
  Re-entering online mode is not enough; the game must be relaunched.
- **The commit needs a clean exit.** The game deletes `15USER.DAT` before writing the new one, so
  a crash or a killed emulator leaves the slot empty and the old calibration in the backup. An
  interrupted commit looks like a failed download even when the download completed.
- **0104 reports the same version as 0101** (`00010100`), so applying it changes nothing visible
  even though it alters seven params.

Version stamps, read from BND4+24: disc `00010000`, 0101/0104 `00010100`, 0107 `00010600`,
0110 `00010810`, 0114 `01001500`.

The `0x038B` version gate (the holder's `current_version`) equals the version of the calibration the client has loaded, not the game build. A client whose title screen reads "Calibrations 1.01" holds 10100; a client on calibration 0114 ("Calibrations 1.15") holds 11500. With `DSO_REGULATION_PUSH_VERSION_REQUIRED=10100`, every push applied on a 1.01 client (2026-12-21).

**Known ceiling:** 0114 downloads in full and then crashes RPCS3 on a `BLUS41045_v01.00` install.
It is an April 2015 payload in a different stamp format and expects a matching title update.
Nothing is written when it fails, so the install survives.

**The event-item chest works.** It is not a calibration problem, an event flag or an opcode. The chest's arm method reads a `u16` threshold from `OnlineEventParam` row 0 and refuses to arm while the per-object claim counter is `>=` it. That row is sixteen zero bytes in every published regulation, so `0 >= 0` held and the chest never opened.

Raising the threshold over `0x038B` arms it (2026-08-06). The claim writes the threshold back into the counter, so each bump reopens it exactly once; that is the weekly rotation, and the server drives it from the event schedule (`DSO_SCHEDULE_FILE`, `internal/server/game/eventchest.go`). Because a claim stays in the save's counter, a later restart on the same save needs a higher `DSO_MAJULA_EVENT_LOCKOUT_COUNTER` or the next ladder step. See `tasks/majula-event-chest.md`.

The prize is row 10045500 of `ItemLotParam2_SvrEvent`, pushed alongside. The client discards a pushed param whose size differs from the loaded one, and the table has two stock shapes: calibrations 0101-0113 have 28 rows / 3876 bytes (byte-identical across all nine), 0114 has 32 rows / 4420 bytes (adds rows 11250, 11260, 11270 and 11280, and slots in 11030, 11180, 11190, 11200 and 11220). The server builds the table that matches `DSO_REGULATION_PUSH_VERSION_REQUIRED` (below 11500: the 0101-0113 shape; 11500 and above: 0114), byte-identical to the stock params, and logs `lot_bytes` (commit 688a469). Before that commit only the 0114 table existed, so on a 0101 client the lot was discarded while the 96-byte `OnlineEventParam` (the same size in every calibration) applied: the 2026-08-06 claim that paid a Torch was the arm-only path, and Torch `60420000` is the stock content of row 10045500.

Scheduled prizes paid out live on a 1.01 client (2026-12-21), each claim made by leaving and re-entering the mansion basement and opening the event chest: Divine Blessing `60105000` x1; Elizabeth Mushroom `60035000` x3, Wilted Dusk Herb `60060000` x2 and Poison Stone `61100000` x5 in one claim; Twinkling Titanite `61000000` x2; Smooth & Silky Stone `50880000` x5. The per-slot quantity byte at row `+0x04+j` is correct, and a `03 01` row with several enabled weight-1.0 slots pays every item in one claim rather than picking one. Majula has two chests at the same coordinates: the ordinary one (`ItemLotParam2` lot 10045500, a Soul Vessel) and the event one (object 10045510, which reads `ItemLotParam2_SvrEvent` row 10045500).

The official event page published prize names, never ids. Every historical prize name-matches `docs/item-ids-0114.md`; that is repo-derived provenance, not the official page's. The ids verified by a live claim are Divine Blessing `60105000`, Elizabeth Mushroom `60035000`, Wilted Dusk Herb `60060000`, Poison Stone `61100000`, Twinkling Titanite `61000000` and Smooth & Silky Stone `50880000`; the rest rely on the name match.

## The random-disconnect bug

**Fixed and confirmed live (2026-08-05, commit 44e701f).** Two full Mirror Knight fights completed
back to back — one ending in the host's death, one in the boss's — with zero pump failures and zero
retransmit stalls. The second ran just under three minutes, the same duration band in which the two
previous attempts died.

Sessions had been dying mid-fight with `rudp: connection died (max retransmits)` while the client
was still actively sending messages seconds earlier. Three independent faults, all fixed.

**0. RACK is a NACK, and ignoring it was the main fault (commit f5af8f8).** The reference calls it "Reject ACK",
says it is "95% sure" that is what it means, and ignores it. The PS3 binary says otherwise: RACK
is a periodic *rejected-packet statistics report* from the client's transmit pump (EBOOT
`0xEA8684` v1.10), carrying a u32 count and u32 byte total, emitted whenever its rejected-bytes
counter is non-zero.

It is the protocol's only NACK, and the situation it reports is unrecoverable by blind
retransmission:

- The client rejects any DAT whose sequence is not exactly `RemoteSequenceIndex + 1` — a **gap**.
- While that gap is open it is **structurally unable to acknowledge anything**: its ack scheduler
  fires only when its last-sent ack differs from its receive index, and the receive index cannot
  advance past a hole. That is the observed "never acknowledges again".
- A retransmission of a sequence it has **already buffered** is discarded in total silence — no
  ack, no RACK, no counter.

So the only packet that can restart the connection is `their_ack + 1`. The server had been
retransmitting the head of its buffer instead, spending the whole 32-second budget on packets the
peer discarded silently. Retransmission now always targets the peer's actual hole, RACK triggers an
immediate fast retransmit, and RACK's ack is consumed — it and ACK are the only opcodes whose ack
counters the client populates when it has nothing new to report, which is why captured RACKs read
`their_ack=1381` while the DATs around them read 0.

Verified identical in v1.00 and v1.10 by byte-diffing the five relevant functions with the region
deltas applied: every differing word is a TOC-relative load or a long branch, zero logic changes.

**1. The ack comparison had a hole at the sequence wrap.** Sequence numbers are 12 bits and wrap
at 4096; the comparison special-cased a wrap only when the current ack sat in the top quarter:

```go
if acked > topQuarter && incoming < bottomQuarter { accept }
else if incoming > acked { accept }
```

If a single ack was lost near the boundary — acked stuck at, say, 3000, next observed ack 5 —
*neither arm fired*. The ack was discarded, every packet then looked unacknowledged, and the
session died on max retransmits about 32 seconds later (160 attempts × 200ms, not the 160s the
constant name suggests). With 4096 sequence numbers and fragmented 1.5 KB ghost uploads, wraps are
frequent, which is why this looked random. Replaced with ordinary modular comparison —
`internal/frpg/rudp/sequence.go`, with wrap tests.

**2. A dropped session was unrecoverable.** Auth tokens have a 30-second TTL refreshed on lookup,
but an established session never looks its token up again — so the token expired 30s in. Harmless
while the session held; fatal once it dropped, because the reconnecting client found its token
gone and sat on `unknown or expired auth token` until it backed out and re-authenticated. The
pump now refreshes the token for every live session, so a token lives exactly as long as its
session.

## Open questions

- **Four unidentified opcodes**: `0x0387`, `0x0388`, `0x038A`, `0x0390` (see "What remains").
- **`start_at`/`end_at` in `0x038B`.** No reader was found in the applier module, but that search could
  not have seen an address-taken comparison, so the fields are unresolved rather than dead. The server
  sends the client's own 2000-01-01 / 2100-01-01 sentinels (`regulationpush.go:23-49`).
- **The Champion's Tablet record name.** The 56-byte record carries a UTF-16 name, and it is open whether that is the PSN online id or the character name: the one stored entry's name, "comradesean", equals its PSN id. Settling it needs a stone offered by a character whose name differs from the PSN id.
- **What sends `0x03B5` (`RequestGetPlayerCharacterList`).** The 2026-12-21 session sent 25 request types and not this one; opening Player Info from the Champion's Tablet does not send it. The remaining candidate is inspecting another player's sign or phantom, which needs two clients.
- **One login failure after a regulation download.** Once after a cold boot the client fetched `regulation_0101.bin` (674,992 bytes; normally it fetches only `contents_0101.bin`), then completed login and auth twice with no game session; the third attempt connected. The server logged at info level, so whether the client sent UDP is unknown. Seen once.

## Settled

- **The declined-invasion push.** `0x03BA` (BreakIn role 1, mode 0) is acted on by the invader's client (2026-12-21). With `DSO_DEBUG_FORCE_BREAKIN_REJECT=1`, one client using a Cracked Red Eye Orb in Forest of Fallen Giants was offered the synthetic target, sent `RequestBreakInTarget` (`0x03D3`), received `0x03BA` 66 ms after the list, and showed "Unable to find a world to invade" at once. With `DSO_BREAKIN_REJECT_PUSH_ID=956` (`0x03BC`) the client kept "Searching for world to invade" for more than 22 s and showed the same message only at its own timeout. Untested: whether a real host's client sends `RequestRejectBreakInTarget` (`0x03D4`) when it declines; that needs two clients.
- **The `0x038B` version gate is the loaded calibration's version.** The holder's `current_version` reads 10100 on a client whose title screen shows "Calibrations 1.01" and 11500 on one that loaded calibration 0114 ("Calibrations 1.15"); it is not the game build. `DSO_REGULATION_PUSH_VERSION_REQUIRED=10100` applied every push on the 1.01 client (2026-12-21). Nothing in the protocol reports the value, and the calibration manifest's `Version` field is 1 in every published manifest, so the operator reads it from the title screen.
- **Push transport.** The PC model — opcode `0x0320`, `msg_index 0xFFFFFFFF`, identity in the first
  protobuf field — is correct on PS3: a rating notification arrived live and summon brokering works.
  Decompilation did not settle this; the live test did.
- **Push aliases.** All 33 are assigned by three formulas — BreakIn `0x3B9+4*mode+role`, Visitor
  `0x3C9+3*mode+role`, QuickMatch `0x3E0+2*role+(1-mode)` — implemented in `breakin.go`, `visitor.go`,
  `quickmatch.go`, with the layout confirmed at the instruction level in v1.00 and v1.10
  (`tasks/remaining-opcodes.md` §D; `docs/protocol-map-ps3.md` §5.2). Live evidence pins `0x03B9` (BreakIn
  target, a real invasion), `0x03C1` (target, Blue Sentinel sessions) and `0x03BB` (allow, via the
  `0x0320` relay).
- **`ManagementTextMessage` (`0x0389`)** draws the banner in the upper left immediately after login
  (live, 2026-08-05). It is not the obelisk. Static analysis did not reach this: the listener sits at
  manager+72 and the code installing it was never found.
- **The Majula obelisk is regulation data, not a push message.** Its text is string id 100 in
  `regulation<Language>.fmg`, one of eleven per-language files inside the regulation archive, each
  holding that one string. English reads "The letters are worn beyond recognition."; every language
  ships its own, which is why the Portuguese release showed a different line. That line is recovered
  byte-exact (UTF-16BE, line break and trailing period included) from calibration 0107's
  `regulationPortuguese.fmg`; 0101 and 0108 do not carry it. The English file is byte-identical across
  all ten published calibrations (worn-letters confirmed in 0104), so the three announcements never
  travelled through calibrations. The server changes the string with a `0x038B` push to the resource
  key `regulation.fmg` (live, 2026-08-07), driven by the event schedule's obelisk states. The three
  Lost Crowns announcements it originally carried are in `docs/worn-writing.md`.
- **`0x038B` applies (live, 2026-08-06).** It replaces one whole resource file in the running client,
  param or FMG, on the next frame, with no restart and no calibration download. `diff_data` is the raw
  file bytes — no container, compression or delta — and for a param the size must match the loaded
  resource exactly. See `tasks/regulation-push-038b.md`.
- **Death counter scope.** `RequestGetTotalDeathCount` (`0x03F0`) carries a zero-byte payload — no area,
  character or scope — so the total is global; the client labels it "deaths worldwide". The reply must
  be sent: an unanswered request is retried until it times out.
- **UDP `msg_index` byte order.** `internal/frpg/rudp/message.go:48,69` writes and reads it
  little-endian, as on TCP, and the PC corpus pairs all 7,739 responses to their requests by that
  little-endian index (`tasks/live-capture-corpus.md`, "Every response is now identified").
- **Login reply address.** The PS3 client parses `RequestQueryLoginServerInfoResponse` as all-varint
  fields with no string, so a protobuf string address is skipped and stays zero; a second machine
  cannot connect, and the first works only because RPCS3 rewrites `0.0.0.0` to `127.0.0.1`. The server
  sends the varint form on PS3 (`internal/server/login/login.go:116-121`).

## Server-assigned ids are never reused

Clients cache state keyed by server-assigned ids across sessions, so a reused id makes a client apply
stale state to new content. When blood-message numbering restarted at 1 after the move to SQLite, a new
message received an id a client had already rated; the client greyed out the rate option for a message
it had never seen and never sent the evaluate.

Message and sign ids start at 100000 and never repeat (`internal/server/store/migrate.go:87-96`,
`internal/server/game/sign.go:31`); ghost and bloodstain ids start at 100000 too (`ghost.go:27`,
`bloodstain.go:32`). Player ids are `AUTOINCREMENT` from 100000, so they are never reused even after
deletes, and the same PSN account always resolves to the same id.

`character_id` is the client's local slot number, not a server-assigned id, so every player has a
character 1. Anything keyed by character is keyed `(player_id, character_id)`. The ranking table is
(`migrate.go:77`); `migrate.go:125-150` migrates the earlier `character_id`-only key, which would have
merged every player's first character into one board entry.

## Next steps

What is left is verification and depth. Mirror Knight and the duelling arenas both ran live on
2026-08-05 (commits 44e701f, a3fdce6), and covenant auto-summons are confirmed for all three covenants
(`docs/features.md` §6).

1. **Live-test a real host declining an invasion.** The rejection push works when forced (see "Settled"); with two clients, check that a declining host sends `RequestRejectBreakInTarget` (`0x03D4`) and that the invader receives `0x03BA`.
2. **Finish matchmaking.** Sign listings are unfiltered; physical distance (`PlayerLocation.position`
   rides in every heartbeat and nothing reads it) is unused; and the Blue Sentinel tier window is
   disputed — the code uses 5/4 (`matchmaking.go:631`), sources split between 5/4 and 7/6, and the
   window is untested live (`tasks/remaining-features.md`, "Confidence in the numbers").
3. **Derive each bell's audible areas from the client binary** rather than walking every map, then set `bellRegions` (`bell.go:299-302`) per bell from that set (`tasks/bell-broadcast.md`). The partial walk with the unfiltered test toll (`DSO_BELL_TEST_SECONDS=45`) heard it in Lost Bastille (area 10160000, activity area 101670, reached from Forest of Fallen Giants) and not in Forest of Fallen Giants (10100000) over two tolls; both match `bellRegions`. Lost Bastille reports area 10160000, previously recorded only for the Servants' Quarters bonfire. Known audible so far: Belfry Luna, Iron Keep/Belfry Sol, Sinner's Rise and Lost Bastille.
4. **Probe the four unidentified opcodes with `0x038C`.** Send it once with short periods and watch the
   log for `game: no handler, not replying` on `0x0387`/`0x0388`/`0x038A`/`0x0390`
   (`tasks/remaining-opcodes.md` §C). The v1.10 warp-screen population hint is not one of them: it is
   `0x03FA` `RequestGetRightMatchingArea`, implemented in `matchingarea.go`.
5. **Persist auth tokens and session keys** (SQLite) so a restarted server can end stale sessions with an RUDP FIN (opcode `0x06`) or resume them, instead of leaving clients to wait out the old connection for about 45 s after a restart. Whether the client acts on a FIN is untested.
