# Extracted game data

Two gitignored directories hold local data (`.gitignore`). **Neither is in the repo**:
`calibrations/` comes out of FromSoftware's own files and is not redistributable, and `data/` is
per-install runtime state. **No test reads either one**: the builders are verified by structural
tests that need only the documented format (`docs/regulation-format.md`). The extracted files
exist for re-verifying a builder against the client's own data.

| Path | Holds |
|---|---|
| `data/` | Runtime state: the sqlite store (`data/dso.db`, `DSO_DATABASE_PATH`) and the server keys (`data/keys`, `DSO_CRYPTO_KEY_DIR`). |
| `calibrations/` | The published contents and regulation archives, one pair per version (`contents_NNNN.bin`, `regulation_NNNN.bin`). The HTTP bootstrap serves them from `DSO_BOOTSTRAP_CALIBRATION_DIR` (`dso.env.example:31`). Sources: `docs/calibration-urls.md`. |

## Getting the data

Everything derives from one file: the regulation archive for the version in use. For 1.14 that
is `regulation_0114.bin`, extracted from the game with `tools/calibration/calibration.py`.

Put it in `calibrations/`, then unpack it:

```sh
python3 tools/calibration/calibration.py unpack \
    calibrations/regulation_0114.bin /tmp/reg0114.bnd
```

That produces a BND4 archive. Everything below reads from it.

### The stock params

To compare a built payload against the *unmodified* files the client loads, extract them into a
scratch directory:

```sh
mkdir -p /tmp/stock0114 /tmp/armed0114

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    OnlineEventParam.param -o /tmp/stock0114/OnlineEventParam.param

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    ItemLotParam2_SvrEvent.param -o /tmp/stock0114/ItemLotParam2_SvrEvent.param

python3 tools/gamedata/regparam.py extract /tmp/reg0114.bnd \
    regulationEnglish.fmg -o /tmp/stock0114/regulationEnglish.fmg
```

### Payload size is fixed

The `0x038B` push replaces one whole resource file in a *running* client, and the client compares
the pushed file's size against the one it loaded and silently discards a mismatch. The event
chest's two payloads are therefore reconstructed in code (`internal/server/game/eventchestparam.go`)
into fixed-size buffers, checked for length by `TestEventChestPayloadsKeepTheirSize` and for
field-level layout by the builder tests (`internal/server/game/eventchest_test.go`). The
reconstructions were verified byte-for-byte against the 0114 stock copies on 2026-12-20.

Hand edits for diff-testing go through `regparam.py patch`, which edits bytes in place and
preserves the size; it never rebuilds a file:

```sh
python3 tools/gamedata/regparam.py patch /tmp/stock0114/OnlineEventParam.param \
    --row 0 --offset 2 --u16 1 -o /tmp/armed0114/OnlineEventParam.param
```

## Provenance of the stock FMG

`regulationEnglish.fmg` was the anchor for the obelisk builder: its bytes were compared word for
word against the client's live buffer at guest `0x312883F0`, and the builder reproduced it exactly
(verified 2026-12-20). `TestObeliskFMGStructure` (`internal/server/game/obelisk_test.go:18`) pins
every field the builder writes.
