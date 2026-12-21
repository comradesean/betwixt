# Kaitai Struct definitions for the Frpg2 wire formats — PC-reference derived

Machine-readable specs for the binary framing Dark Souls 2/3 clients speak to their
servers. Written 2026-08-05; updated 2026-12-20.

## Provenance — read this first

Everything in this directory is derived from the community **PC reference**
implementation (a gitignored local checkout) plus our own Go implementation —
both of which target **PC / Scholar of the First Sin**. Hence `pc/`.

Our actual target is **PS3 / original Dark Souls 2 (BLUS41045)**, which differs on two
axes at once: platform *and* edition. The sibling `../ps3/` directory is populated from
**decompilation of the PS3 EBOOT** plus live console captures, and where the two
disagree, `ps3/` wins.

The login and auth specs here happen to be independently **byte-verified against a real
PS3 client**, so they are trustworthy for both platforms. The game-service specs are
**live-verified on PC** (2026-08-07) and the PS3 game service is separately
**console-confirmed** in `../ps3/` — see the verification table below.

## Layout

```
docs/proto-kaitai/pc/
  incoming/    client -> server   (what the server parses)
  outgoing/    server -> client   (what the server emits)
```

Each direction has one file per protocol:

| Protocol | Transport | Port (PS3 / PC) | Files |
|---|---|---|---|
| Login | TCP, RSA | 50011 / 50050 | `frpg2_login_in.ksy`, `frpg2_login_out.ksy` |
| Auth | TCP, RSA then AES-CWC | 50000 | `frpg2_auth_in.ksy`, `frpg2_auth_out.ksy` |
| Game | UDP, AES-CWC + reliable-UDP | 50010 / 50000-50001 | `frpg2_game_in.ksy`, `frpg2_game_out.ksy` |

Game port: 50010 is the PS3 value (console-confirmed) and the default of the external
reference implementation this server follows; live PC sessions ran 50000/50001, varying
per session — do not hardcode it.

The split is by direction because the two directions are genuinely **not symmetric**:

- Login/auth use different RSA paddings per direction (OAEP inbound, X9.31 outbound).
- The auth reply to `request_handshake` is sent **in the clear** while the request is encrypted.
- The game UDP datagram carries an 8-byte auth token and a packet-type byte **only**
  client->server; the server->client datagram has neither.
- The reliable-UDP connection prefix (35 bytes) is only ever sent by the client.

## What these cover, and what they don't

These describe **framing**: length prefixes, headers, cipher envelopes, the reliable-UDP
packet/fragment/message layers, and the handful of raw fixed-size structs (the handshake
blob, key material, and `Frpg2GameServerInfo`).

They deliberately stop at the **protobuf** boundary. Message bodies above the framing are
protobuf, which Kaitai does not parse; use the `.proto` definitions and
`../../protocol-map.md` for those. Where a body is protobuf the spec exposes it as an opaque
byte slice and names the expected message in a `doc`.

Encrypted regions are likewise opaque — Kaitai cannot decrypt. Each spec marks the exact
byte ranges that are ciphertext and documents the cipher, so a decode is a two-pass job:
parse the envelope here, decrypt, then re-parse the plaintext with the inner type.

## Verification status

| Spec | Status |
|---|---|
| `frpg2_login_in` / `frpg2_login_out` | **Byte-verified** against a real PS3 client, 2026-08-04 |
| `frpg2_auth_in` / `frpg2_auth_out` | **Byte-verified** — full four-stage handshake, 2026-08-05 |
| `game_server_info` (in `frpg2_auth_out`) | **Known wrong on PS3; PS3 layout RESOLVED.** The PS3 client requires a strict 56-byte struct (hard equality check at 0x167091c); decomp is complete, the struct is documented in `../ps3/`, and the Go server emits it (`internal/server/auth/gameserverinfo.go`). |
| `frpg2_game_in` / `frpg2_game_out` | **Live-verified on PC** (2026-08-07, nine decrypted sessions; corpus since grown to 25,851 messages). PS3 side console-confirmed in `../ps3/` (2026-08-05, against our own server — not FromSoftware live traffic). |

The old gap is closed on both ends: the auth *framing* is proven, and the 184-byte
`Frpg2GameServerInfo` problem is resolved for PS3 — the client's strict 56-byte struct
is documented in `../ps3/` and is what the Go server emits. The game-service specs have
been exercised since: live-verified on PC and console-confirmed for PS3. The remaining
honest caveat is provenance, not correctness — the PS3 confirmation ran against our own
server plus retail disassembly, not FromSoftware live traffic.

Byte-order note worth flagging, since it is easy to get wrong: nearly everything is
big-endian, but `msg_index` is **little-endian** in both the TCP and UDP message headers, the
reliable-UDP fragment `packet_counter` is little-endian, and the UDP message response header
is little-endian where the TCP one is big-endian.

## Using them

```sh
ksv docs/proto-kaitai/pc/incoming/frpg2_auth_in.ksy                   # visualise (GUI loads a capture)
kaitai-struct-compiler -t python docs/proto-kaitai/pc/incoming/*.ksy  # generate a parser
```
