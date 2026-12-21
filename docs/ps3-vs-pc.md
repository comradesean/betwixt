# DS2 PS3 vs. the PC reference (SOTFS)

The PC reference targets **Dark Souls 2: Scholar of the First Sin on PC
(Steam app 335300)**. The target is **BLUS41045 — original Dark Souls 2 on PS3**. Two axes of
difference at once: platform (PS3/PSN vs PC/Steam) and edition (vanilla vs SOTFS).

This file records what has been observed, separated by evidence strength, so that
supporting both platforms means filling in a table rather than re-deriving everything.

Evidence levels used below:
- **Confirmed** — observed against a real BLUS41045 client under RPCS3, with bytes on record.
- **Reference** — documented by the PC reference; not yet checked on PS3.
- **Assumed** — inferred, not verified. Treat as a hypothesis.

---

## Confirmed SAME (do not "fix" these for PS3)

Verified identical.

| Thing | Evidence |
|---|---|
| **AES-CWC-128 tag algorithm** | Building the reference's `aes_modes/cwc.c` (PC-derived) and feeding it a captured PS3 exchange reproduces the console's tag **byte-for-byte**. A tag mismatch during bring-up was a byte-order bug in this implementation, not a platform difference. See `internal/crypto/cwc` and `TestConsoleCapture` (`internal/crypto/cwc/cwc_test.go:157`). |
| **AES-CTR keystream** | Counter block `0x80 \|\| IV(11) \|\| be32 counter`, first data block uses counter 1. Ciphertext matched the console exactly even while the tag was wrong. |
| **TCP cipher framing** | `IV(11) \|\| tag(16) \|\| ciphertext`, with the IV also used as the authenticated header. Identical to `CWCCipher::Decrypt`. |
| **Handshake key-exchange blob** | 27 bytes = 11 random + 16 zero. The reference's comments call this "not sure what's going on with this payload"; it is simply `IV length (11) + tag length (16)`. |
| **Login RSA public key** | The PS3 login key at `0x17FB338` is **byte-identical** to the key the PC reference searches for and patches on PC (`DS2_ReplaceServerAddressHook.cpp`). Same key ships on both platforms. |
| **Auth stage sequence** | RequestHandshake → GetServiceStatus → KeyMaterial → ticket. Matches `AuthClient.cpp`'s state machine. |
| **UDP ciphers** | Server and client UDP ciphers share the CWC hash. `internal/crypto/frpgcipher/cwc_udp.go` implements both framings (`IV \|\| tag \|\| ciphertext` server→client; `token \|\| IV \|\| tag \|\| ptype \|\| ciphertext` client→server), and every game session runs over them. |

---

## Confirmed DIFFERENT

| Thing | PC / SOTFS (reference) | PS3 / BLUS41045 (observed) |
|---|---|---|
| **Identity** | Steam ID | **PSN online ID.** The proto field named `steam_id` carries it verbatim (observed: `comradesean`). The field is generic; only the naming is Steam-flavored. |
| **Ticket validation** | Steam `BeginAuthSession` | **PSN NP ticket.** Needs a different validator. Validators implement `identity.Validator` (`internal/identity/identity.go:21`); only the no-op validator is wired (`internal/server/core/core.go:66-74`), so tickets are accepted unchecked. |
| **Embedded RSA keys** | The reference searches for one key string | **Two** distinct 2048-bit e=3 PEMs, 426 bytes each: `0x17FB338` (login, = PC's key) and `0x189AB48` (not the login key; patching it breaks the flow). |
| **Client redirection** | DLL injection; `memcpy` over the key found in process memory | **RPCS3 `patch.yml`** (`utf8` entries at both vaddrs) or an EBOOT patch on real hardware. See `tools/rpcs3/dso.yml`. |
| **Login port** | 50050 | **50011** |
| **Login hostname** | Steam-side host | `frpg2-ps3-ope.fromsoftware.jp` |
| **HTTP preflight** | not present in the reference | PS3 GETs `contents_0101.bin` from `frpg2-ps3-internal.s3-website-us-west-2.amazonaws.com` before going online. Origin was still live as of 2026-08-04; the server serves its own copy through the HTTP bootstrap from `DSO_BOOTSTRAP_CALIBRATION_DIR` (`calibrations` in `dso.env.example:31`). Observed **non-blocking** — the client proceeded to login in a run where it never issued the fetch. |
| **Opcode set** | `docs/protocol-map.md` (reference-derived) | Recovered from the binary in `docs/protocol-map-ps3.md`, which lists 14 places the PC map is wrong for PS3 (§8.2). `0x03FB`–`0x03FD`, `0x03FF` and `0x0400` have no code in BLUS41045; the BreakIn pushes sit at `0x03B9`–`0x03C8`; `0x03FA` exists from v1.10 on (`internal/server/game/versions.go`). |

---

## Open / unverified

- **`app_version`.** PC/SOTFS sends 17039619 (`0x1040103`). The recorded PS3 value, 16912640
  (`0x1020000`), is arithmetically inconsistent (`0x1020000` = 16,908,288; 16,912,640 =
  `0x1021100`), and the true PS3 value is unverified (`tasks/wire-critical-flags.md` §8). The server
  does not hardcode it: with `DSO_AUTH_ENFORCE_APP_VERSION` set it gates on
  `DSO_AUTH_APP_VERSION_MIN`/`_MAX` (`internal/config/config.go:302-304`).
- **`sceNpMatching2`.** RPCS3 stubs `sceNpMatching2RegisterLobbyEventCallback` (`todo()`); DS2's
  P2P matching runs through NexusRevolution2 (`docs/protocol-map-ps3.md` §5.2.8). Whether
  RPCS3-to-RPCS3 P2P works is unverified.
- **NP ticket format.** Stage 4 runs on every login (`internal/server/auth/auth.go:113-115`) and the
  ticket bytes reach the validator (`auth.go:235-247`), but only the no-op validator is wired
  (`internal/server/core/core.go:66-74`). Nothing parses the ticket and its format is undocumented.

---

## Design implication

The platform split is narrower than expected. Crypto, framing, and the login key are shared;
what differs is **identity, version, and how the client is redirected to the server**. So
supporting PC alongside PS3 is mostly a matter of a platform-scoped config bundle
(ports, hostnames, `app_version`, ticket validator) rather than a second protocol family, unlike
the Frpg (v1) split for Demon's Souls / DS1, which does need its own transport and crypto.
