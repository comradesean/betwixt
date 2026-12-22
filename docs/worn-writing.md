# The worn writing — the Majula obelisk

> "The letters are worn beyond recognition."

That is what the obelisk in Majula says when nothing is being announced, and it is what every
player has seen since the servers went down. It is not a placeholder: FromSoftware used this
stone as a live noticeboard, rewriting it three times in 2014 to announce the Lost Crowns
trilogy, and the worn-letters line is the resting state between announcements.

The server can write to it again over the same channel: see [How it was delivered](#how-it-was-delivered) and [Writing to it](#writing-to-it).

## What it actually is

The obelisk's text is **string id 100 of the regulation FMG** — one small file inside the
regulation archive that exists to hold this single string and nothing else, in eleven
per-language copies (`regulationJapanese.fmg`, `regulationEnglish.fmg`, ...).

The English file is 128 bytes. The string occupies exactly 40 characters, which is the length of
the worn-letters line — so the file was sized around its own default.

Each language carries its own default text, not a literal translation of the English: calibration
0104's French FMG reads *"Le temps a rendu les inscriptions illisibles."* — "time has made the
inscriptions illegible" — where English reads "The letters are worn beyond recognition."

The English file is byte-identical across all ten published calibrations, including two dated on
event days (worn-letters confirmed in 0104). The Portuguese file is not identical: calibration
0107 carries the Portuguese line recorded below, while 0101 and 0108 do not. The three
announcement lines never travelled through the calibration channel at all.

## The three announcements

Each teaser named the way in to the DLC it was announcing, not the DLC's own name.

| DLC | Released | The obelisk read | Way in |
|---|---|---|---|
| **Crown of the Sunken King** | 2014-07-22 | Seek the land of an ancient king,<br>in the Black Gulch, deep below | Black Gulch → Shulva |
| **Crown of the Old Iron King** | 2014-08-26 | Seek the land of an ancient king,<br>past the Iron Keep, upon a sea of flame | Iron Keep → Brume Tower |
| **Crown of the Ivory King** | 2014-09-30 | Seek the land of an ancient king,<br>sealed away, at the Shrine of Winter | Shrine of Winter → Eleum Loyce |

Every line opens with *Seek the land of an ancient king* and then gives a place, on two lines.

*On the third line's casing: mod #1093 capitalizes it — "Sealed away" — but capitalizes the other
two teasers as well, which is normalization, not evidence. The original casing is unknown; the
lowercase in the table follows the teaser-1 primary capture.*

**Timing.** Teaser 1 went live on its DLC's release day — zero lead time — and its window is
anchored to patch 1.08. Teaser 3's exact revert date is unknown (the schedule seeds Dec 31 2014
as an approximation); after the announcement era the stone rested at the worn-letters default
until the 2024-03-31 sunset.

A fourth state sat outside the announcements, Portuguese-only. From roughly late April to July
2014 — it ended when the first teaser landed for every client — the Portuguese release read
*"Os gigantes cruzaram os mares, / talvez para voltar para casa."* ("the giants crossed the
seas, perhaps to return home"). The line was recovered byte-exact from
`regulationPortuguese.fmg` in calibration 0107 — UTF-16BE, line break and trailing period
included — and at ~54 characters it outruns the 40-character English slot, so the per-language
files differ in shape as well as wording.

> **Not seeded.** The shipped reference schedule
> (`config/schedules/majula-events-schedule.json`) carries only the three
> all-version teasers: its text serves one slot for all clients, so seeding
> this line would push Portuguese to everyone — and in rotation mode would
> replay it forever. The recovery lives here and in calibration 0107.

### References

- **Crown of the Sunken King** — <https://imgur.com/mCuFiYD> (a capture of the Black Gulch
  line), <https://youtu.be/06-7d_uM770?t=24> (an item-menu thumbnail); the best primary capture
  is a same-day Reddit shot (post 2bcrye), not linked here
- **Crown of the Old Iron King** — <https://www.youtube.com/watch?v=DiPh1WMObUU&t=12s> (a guide,
  not an obelisk capture)
- **Crown of the Ivory King** — <https://youtu.be/lA2_2nxymqg?t=1> (a gameplay guide, not an
  obelisk capture)

> **Pairing.** The table pairs each line with its DLC by the in-game entrance, which is not in
> doubt: Shulva is entered from the Black Gulch with the Dragon Talon, and Brume Tower from the
> Iron Keep with the Scorching Iron Scepter. The links above are filed by that pairing; source
> captures filed under the opposite DLC do not change it.

## How it was delivered

Not through the calibration download: the teaser lines were never shipped in calibration data —
0108's BND4 was scanned in every language and they are absent. A patch is not ruled out, so the
best-evidenced reading is the push route: **`0x038B
RegulationFileUpdatePushMessage`**, a live server push that replaces one whole file in the
running game — the same message that drove the weekly Majula event chest.

The client keys the resource as the bare name **`regulation.fmg`**. The applier memcpys the
payload straight into the buffer the file was loaded into and the new text is live without a
restart.

Full mechanism, and how the key was recovered from a running client, in
[`tasks/regulation-push-038b.md`](../tasks/regulation-push-038b.md).

## Writing to it

Point `DSO_SCHEDULE_FILE` at a schedule file and set the text on an obelisk state — a window
plus a `text` field:

```
{"start": "2014-07-22T00:00:00+09:00", "end": "2014-08-26T00:00:00+09:00",
 "text": "Seek the land of an ancient king,\nin the Black Gulch, deep below"}
```

The server builds the whole FMG around the text — there is no file to edit. `\n` starts a new
line, since a JSON string cannot carry a real one.

Three constraints:

- **489 UTF-16 units.** The client's buffer for this resource is 1024 bytes and *neither* apply
  route compares the payload against it (`internal/server/game/obelisk.go:39-46`), so overrunning
  corrupts the client rather than failing. Schedule validation refuses oversize text rather than
  truncating it (`internal/config/schedule_test.go:86-126`).
- **Push before Majula loads.** The `.fmg` route writes into the loaded buffer, but Majula copies
  the string into its own display state at map load. A push while the player is already standing
  there does not change the stone until the player leaves and comes back. The server pushes at
  login (the push delay is 0 and set in code, `internal/config/config.go:135,148-149`), which is
  the right order.
- **A later push replaces the text; only a game restart restores the stock text.** A second obelisk push in one game session replaces the first (Black Gulch text, then Iron Keep text, 2026-12-21), and a schedule boundary re-pushes the new state's text to a connected client. The server never pushes the stock worn-letters text, so when no state matches, the last pushed text stays in client memory until a full game restart (`config/schedules/majula-events-schedule.json`, `obelisk._note`). The stone copies its text at map load, so a change shows after warping out and back or reloading the area.

The event chest carries the same caveat: its arm method may only fire at map load, so a fresh
push does not refresh a player already standing in the room; the player must leave and return.

New messages that keep the original's shape — one opening line, one place, at most about forty
characters a line — match the stone's history.
