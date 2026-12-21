# Extracted game data

Two directories hold resources extracted from the retail game. **Neither is in the
repo**, and neither can be: they come out of FromSoftware's own files and are not
redistributable. Both are gitignored, and **no test reads either one** — the
builders are verified by structural tests that need nothing but the documented
format (docs/regulation-format.md). The data exists for re-verifying a builder
against the client's own files.

| Path | Holds |
|---|---|
| `data/` | What the server serves at runtime — regulation-push payloads, the sqlite store. |
| `calibrations/` | The extracted regulation and contents archives, one pair per published version. |

## Getting the data

Everything derives from one file: the regulation archive for the version you are
running. For 1.14 that is `regulation_0114.bin`, extracted from the game with
`tools/calibration/calibration.py`.

Put it in `calibrations/`, then unpack it:

```sh
python3 tools/calibration/calibration.py unpack \
    calibrations/regulation_0114.bin /tmp/reg0114.bnd
```

That produces a BND4 archive. Everything below reads from it.

### The stock params

To compare a payload you built against the *unmodified* files the client loads,
pull them out of the archive:

```sh
mkdir -p data/regpush/stock data/regpush/armed

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    OnlineEventParam.param -o data/regpush/stock/OnlineEventParam.param

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    ItemLotParam2_SvrEvent.param -o data/regpush/stock/ItemLotParam2_SvrEvent.param

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    regulationEnglish.fmg -o data/regpush/stock/regulationEnglish.fmg
```

### The armed variants

`data/regpush/armed/` holds the same files with our edits applied. It is no
longer consumed by the server — the chest and obelisk payloads are
reconstructed in code — and is kept only for local diff-testing with
`tools/gamedata/regparam.py`. The files are **patched in place, never
rebuilt**:

```sh
python3 tools/gamedata/regparam.py patch data/regpush/stock/OnlineEventParam.param \
    --row 0 --offset 2 --u16 1 -o data/regpush/armed/OnlineEventParam.param
```

This is not a style preference. The `0x038B` push replaces one whole resource file
in a *running* client, and the client compares the pushed file's size against the
one it loaded and discards a mismatch without a word. Editing bytes in place
cannot change a length; rebuilding one can. The event chest no longer pushes files
from here: its two payloads are reconstructed in code
(`internal/server/game/eventchestparam.go`) into fixed-size buffers, checked for
length by `TestEventChestPayloadsKeepTheirSize` and for field-level layout by
the builder tests. The reconstructions were verified byte-for-byte against the
0114 stock copies on 2026-12-20, before `data/regpush/` left the working tree.

## Provenance of the stock FMG

`regulationEnglish.fmg` was the anchor for the obelisk builder: its bytes were
compared word for word against the client's live buffer at guest `0x312883F0`,
and the builder reproduced it exactly (verified 2026-12-20). A synthetic file
would have proved nothing. `TestObeliskFMGStructure` now pins every field the
builder writes.