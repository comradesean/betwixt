# Game data the build and tests need

Two directories hold resources extracted from the retail game. **Neither is in the
repo**, and neither can be: they come out of FromSoftware's own files and are not
redistributable. A fresh clone has neither, and everything that reads them skips.

| Path | Holds |
|---|---|
| `data/` | What the server serves at runtime — calibrations, regulation-push payloads, the sqlite store. |
| `calibrations/` | The extracted regulation and contents archives, one pair per published version. |

Both are gitignored. If a test skips without telling you why, it is almost certainly
one of these.

## Which tests need what

| Test | Needs |
|---|---|
| `TestObeliskFMGMatchesStockFile` | `data/regpush/stock/regulationEnglish.fmg` |
| `TestSvrEventLotParamMatchesStockFile` | `data/regpush/stock/ItemLotParam2_SvrEvent.param` |
| `TestOnlineEventParamMatchesStockFile` | `data/regpush/stock/OnlineEventParam.param` |
| `TestRegulationPushPayloadSizeUnchanged` | `data/regpush/stock/` and `data/regpush/armed/` copies of `OnlineEventParam.param` |

The skip is deliberate: these assert *byte-level* properties of real game files,
and there is no honest way to fake that. But it means `go test ./...` passing on a
clone does **not** mean those invariants were checked. If you are changing the
obelisk builder or the chest payloads, extract the data first.

## Getting the data

Everything derives from one file: the regulation archive for the version you are
running. For 1.14 that is `regulation_0114.bin`, extracted from the game with
`tools/calibration/calibration.py`.

Put it in `data/calibrations/`, then unpack it:

```sh
python3 tools/calibration/calibration.py unpack \
    data/calibrations/regulation_0114.bin /tmp/reg0114.bnd
```

That produces a BND4 archive. Everything below reads from it.

### The stock params

The chest and regulation-push tests compare against the *unmodified* files the
client loads. Pull them out of the archive:

```sh
python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    OnlineEventParam.param -o data/regpush/stock/OnlineEventParam.param

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    ItemLotParam2_SvrEvent.param -o data/regpush/stock/ItemLotParam2_SvrEvent.param

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    regulationEnglish.fmg -o data/regpush/stock/regulationEnglish.fmg
```

### The armed variants

`data/regpush/armed/` holds the same files with our edits applied — the payloads
of the manual `DSO_REGULATION_PUSH_FILE` workflow. They are **patched in place,
never rebuilt**:

```sh
python3 tools/gamedata/regparam.py patch data/regpush/stock/OnlineEventParam.param \
    --row 0 --offset 2 --u16 1 -o data/regpush/armed/OnlineEventParam.param
```

This is not a style preference. The `0x038B` push replaces one whole resource file
in a *running* client, and the client compares the pushed file's size against the
one it loaded and discards a mismatch without a word. Editing bytes in place
cannot change a length; rebuilding one can. The event chest no longer pushes files
from here: its two payloads are reconstructed in code
(`internal/server/game/eventchestparam.go`) into fixed-size buffers, pinned
byte-for-byte against the stock copies by the drift tests, and
`TestEventChestPayloadsKeepTheirSize` checks their lengths.

## Provenance of the stock FMG

`regulationEnglish.fmg` is the anchor for the obelisk builder: its bytes were
compared word for word against the client's live buffer at guest `0x312883F0`. If
the builder reproduces it exactly from its own text, every field it writes is
right. A synthetic file would prove nothing.