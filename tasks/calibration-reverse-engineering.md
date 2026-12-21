# Calibration payload authoring — RE record

**Recovered 2026-08-05.** The 256-byte RSA header format reproduces all twenty archived
headers byte for byte, and authoring works: `tools/calibration/calibration.py`. The current
specification is `docs/regulation-format.md`. This file records the pre-solution analysis; each
section states which of its conclusions no longer hold.

The plaintext is `n - (header^3 mod n)`, not `header^3 mod n`. That negation is why OAEP, PKCS#1
v1.5 and constant-XOR all failed. The struct is `0x6B`, 141 × `0xBB`, `0xBA`, `"ENCR"`, version,
`SizeOrg` as u64 **LE**, the 16-byte IV, 16 zero bytes, `HMAC-SHA1(hmacKey, plaintext[:SizeOrg])`,
zeros, `0xCC`.

Two statements below are corrected by `docs/regulation-format.md`: the key at `0x189AB48` is the
**calibration** key, not the login key; and calibration 0114 changes **four** params in the event
chain, not one.

The Majula event chest is not a calibration problem. It is gated by a `u16` threshold in
`OnlineEventParam` row 0, zero in every published regulation, and it was armed live on 2026-08-06
by pushing a replacement `OnlineEventParam` over `0x038B` (`docs/STATUS.md`, "Delivering a calibration, end to end";
`tasks/majula-event-chest.md`). The chest is not `ResultEventParam`-gated: none of the 82
`ResultEventParam` rows references its lots (`docs/regulation-format.md` §11.3).

## What already works

Serving calibrations end to end is **done and verified**. A real client was moved 1.01 → 1.06 →
1.13 → 1.15 by serving self-hosted payloads, and the copy it stored is byte-identical to the served file.

- All ten published calibrations are archived in `calibrations/` (gitignored).
- `DSO_CALIBRATION_VERSION` answers the hardcoded `contents_0101.bin` request with any version.
- The full loop, storage format, and the three behaviours that make it look broken are documented
  in `docs/STATUS.md` under "Delivering a calibration, end to end".

## The container format

```
offset 0x000   256 bytes   RSA-2048 header, e=3, verified with the key at EBOOT 0x189AB48
                           (v1.00) / 0x1910670 (v1.10). Carries the AES IV. Format: docs/regulation-format.md.
offset 0x100   N bytes     AES-128-CBC, N 16-aligned.  SizeEnc = 256 + ceil16(SizeOrg)
```

- **AES key** `739c12a4f1a252662850ebb02ddd3402` = `MD5(k1)^MD5(k2)^MD5(k3)`
- **HMAC key** `9b0e703f14bbda7f2b63efb7b71fa5192bb7727a` = `SHA1(k1)^SHA1(k2)^SHA1(k3)`
- k1/k2/k3 are 32-char strings at EBOOT `0x01D50208` / `0x01D501E0` / `0x01D501B8`:
  `Pe8krXyIwOxgFgQfORsHtDyReIt4VZKI`, `kyvUsGcL2sQdh6s4ihbbfwoYaxRg_0Ap`,
  `tsmEtjATsjM9uQKrgZ1vg03ItJKEg9L5`
- Manifest plaintext is ASCII `KEY\t = \tVALUE`, parsed with `strtol`. Payload plaintext is a
  DCX; `zlib` inflate `pt[0x4c:SizeOrg]` gives the BND4.
- Integrity: `HMAC-SHA1(hmacKey, inflated_bnd)` must equal the manifest's `DIGEST`.

**IVs do not need the RSA header to read an existing file** — recover them from known plaintext,
since CBC gives `IV = D(C1) XOR P1`:

- manifests always begin `Patch.List.Count` (exactly 16 bytes)
- regulations always begin with the DCX magic `44 43 58 00 00 01 00 00 00 00 00 18 00 00 00 24`

That trick decrypted all twenty archived files and every HMAC matched its manifest digest.

## The RSA header: pre-solution analysis

**The 256-byte RSA header format** (recovered 2026-08-05; see the top of this file). Writing a payload the client accepts requires producing a
valid header, which carries the IV. With `m = c^3 mod n` over two samples, 214 of 256 bytes are
identical and three fields vary:

```
m[150:154]   4 B    length or version
m[158:175]  17 B    likely the IV
m[190:211]  21 B    likely a digest
```

Ruled out already: raw fields, constant-XOR at every offset, RSA-OAEP-SHA1 (EM[0]=0x2b not 0x00,
DB[:20] != SHA1("")), PKCS#1 v1.5. The missing transform is the negation `n - m`.

**Two inputs made it solvable:**

1. **Twenty samples now, not two.** Every archived file has a *known* IV (recovered as above), a
   known SizeOrg and a known DIGEST. That is twenty (header, IV, size, digest) tuples to solve
   the layout by differencing — the original analysis had two.
2. **Forging is unnecessary.** The header is verified with the key at `0x189AB48` /
   `0x1910670`, and `tools/rpcs3/dso.yml` contains a (disabled) patch replacing that key with the
   project's own. With that key in place, headers are signed with the project's private key.

Unused lead, recorded for reference: the code consuming the 256-byte header is among the OpenSSL
`AES_set_decrypt_key` / `AES_cbc_encrypt` callers. The inverse S-box is at VA `0x17E9F30` (only
the inverse table is present — the client only decrypts), but nothing references it via a data
word, so it is materialised by `lis/ori` or through an unresolved anchor.

## The 0114 negative result

Calibration **0114 installed successfully** on a v1.10 client and the chest stayed empty.

- `ItemLotParam2_SvrEvent.param` is byte-identical across 0101–0113; only 0114 changes it.
- 0114 adds lots 11250/11260/11270 (guaranteed Human Effigy) and 11280 (Titanite Chunk 90 /
  Slab 5 / Twinkling 3 / Petrified Dragon Bone 2), and upgrades 11180 to that same weighted drop.
- Those lots were present in the client's regulation and nothing appeared.

The selector is regulation data, not a server-side trigger: the chest's arm method (`0x58E360`)
refuses to arm while its per-object claim counter is `>=` the `u16` at `OnlineEventParam` row 0
`+2`, and that row is zero in every published regulation (`tasks/majula-event-chest.md`, "THE
GATE"). None of the three server-side candidates is the trigger:

- no event flag or script is involved (`tasks/majula-event-chest.md`, "What this corrects");
- `RequestNotifyRingBell` `0x03EE` is the belfry bell (`tasks/bell-broadcast.md`);
- `0x038C` `PlayerInfoUploadConfigPushMessage` is upload scheduling only
  (`tasks/majula-event-chest.md`, "The two pushes").

The chest arms when a replacement `OnlineEventParam` is pushed over `0x038B`
(`tasks/regulation-push-038b.md`).

## Related

- `docs/STATUS.md` — the working delivery loop and save-slot format
- `tools/rpcs3/dso.yml` — the calibration-key patch, currently disabled
- `docs/regulation-format.md` — the full format specification
- `tools/calibration/calibration.py` — reader/writer
