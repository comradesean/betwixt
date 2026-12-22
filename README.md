# Lands Betwixt Reborn

Lands Betwixt Reborn is a clean-room online server for **Dark Souls II** on PlayStation 3 (BLUS41045), written in Go. It implements the login, authentication and game services the retail client connects to, and restores the online features FromSoftware shut down on 31 March 2024.

The protocol is reverse-engineered from the game binary and from captured client traffic.

* [Features](#features)
* [Requirements](#requirements)
* [Setup](#setup)
* [Configuration](#configuration)
* [Troubleshooting](#troubleshooting)
* [Repository layout](#repository-layout)
* [Documentation](#documentation)
* [Development](#development)

## Features

Two RPCS3 clients on separate machines play together against this server. These features have been exercised end to end in that setup:

* **Blood messages**: placed, listed, rated across clients, with the rating notification delivered live to the author. Persisted.
* **Bloodstains and ghosts**: death replays and the phantoms of online players.
* **Summon signs**: brokered between host and summoner.
* **Invasions**: Cracked Red Eye Orb, Cracked Blue Eye Orb (sin-gated) and Dark Chasm of Old.
* **Covenant auto-summons**: Bell Keepers, Rat King and Blue Sentinels.
* **Looking Glass Knight**: the boss summons a real player as a Mirror Squire.
* **Arenas**: 1v1 duels. A full duel has been completed at Undead Purgatory; the Cathedral of Blue venue uses the same code and is untested.
* **World death counter**: the Majula monument shows deaths worldwide. Persisted.
* **Belfry bell toll**: a ring is broadcast to players in the matching belfry region.
* **Matchmaking filters**: Soul Memory tier, covenant pool and activity area.
* **Calibration delivery**: the server serves any of the ten published regulation payloads.
* **Live resource push (`0x038B`)**: replaces a param or text file in a running client with no restart. This drives the weekly **Majula event chest** and the **Majula obelisk** text, both dormant since 2014.
* **Post-login banner**: free text shown in the upper left after entering online mode.

The Champion's Tablet leaderboard is implemented and unit-tested; the tablet opens in game. [`docs/STATUS.md`](docs/STATUS.md) records what is proven live and what is not.

**Not supported:**

* **Real PS3 hardware is untested.** The DNS redirect is implemented, but the login-key patch exists only as an RPCS3 patch.
* **Authentication accepts any ticket.** The default auth mode is `noop`. Do not expose the server to an untrusted network.

## Requirements

| Component | Version / notes |
|---|---|
| Go | 1.26 or later (see `go.mod`) |
| RPCS3 | A current build, with an [RPCN](https://rpcs3.net/quickstart) account |
| Dark Souls II | BLUS41045, launch disc (v1.00) or title update v1.10, installed in RPCS3 |
| Network | The server machine and every RPCS3 machine on the same LAN |

Ports used by the server:

| Port | Protocol | Service | Configurable |
|---|---|---|---|
| 50011 | TCP | Login | `DSO_SERVER_LOGIN_PORT` (the client always dials 50011) |
| 50000 | TCP | Auth | `DSO_SERVER_AUTH_PORT` |
| 50010 | UDP | Game | `DSO_SERVER_GAME_PORT` |
| 80 | TCP | Calibration bootstrap (HTTP) | `DSO_BOOTSTRAP_HTTP_PORT` (the client always dials 80) |
| 53 | UDP | DNS redirect, real hardware only | `DSO_DNS_PORT` |

## Setup

The steps below take a fresh clone to two RPCS3 clients playing online. Commands are run from the repository root.

### 1. Build

```sh
git clone https://github.com/comradesean/betwixt.git
cd betwixt
go build -o dsoserver ./cmd/dsoserver
go build -o dsotool ./cmd/dsotool
```

On Windows, name the outputs `dsoserver.exe` and `dsotool.exe`.

### 2. Download the calibration files

Before going online the client downloads `contents_0101.bin` over HTTP and then the `regulation_0101.bin` it names. If that download fails, the game stays offline. FromSoftware's bucket still serves both files:

```sh
mkdir -p calibrations
curl -o calibrations/contents_0101.bin   http://frpg2-ps3-internal.s3-website-us-west-2.amazonaws.com/contents_0101.bin
curl -o calibrations/regulation_0101.bin http://frpg2-ps3-internal.s3-website-us-west-2.amazonaws.com/regulation_0101.bin
```

Check the downloads:

```sh
sha1sum calibrations/contents_0101.bin calibrations/regulation_0101.bin
# dc2c58c52c3e7ccc2ba2b2b391ebb1028a5e667b  calibrations/contents_0101.bin
# 88112f633d750a38c59311c1386b1cdcddab70f3  calibrations/regulation_0101.bin
```

The other nine versions, their hashes and the version caveats are in [`docs/calibration-urls.md`](docs/calibration-urls.md). `calibrations/` is gitignored.

### 3. Configure

```sh
cp dso.env.example dso.env
```

Edit `dso.env`:

| Setting | Value |
|---|---|
| `DSO_SERVER_ADVERTISE_ADDRESS` | The server machine's LAN IP, e.g. `192.168.1.50`. **Not** `127.0.0.1`. |
| `DSO_DNS` | `0` for RPCS3 (RPCS3 redirects the hostnames itself, step 5). On Windows, UDP 53 is often held by the system (svchost, Internet Connection Sharing), so `1` may fail to bind there. |
| `DSO_BOOTSTRAP_HTTP` | `1` |
| `DSO_BOOTSTRAP_CALIBRATION_DIR` | `calibrations` |

The advertise address is written into the login and auth replies. A wrong value produces a client that authenticates and then never sends a game packet. Every other setting is documented in `dso.env.example`. The server loads `dso.env` from the working directory; real environment variables override it.

### 4. Install the RSA key patch in RPCS3

The client encrypts its login stream with an RSA public key embedded in the EBOOT. The patch replaces that key with the server's public key, and the server decrypts with the matching private key in `data/keys/server.private.pem`.

**With the project key pair** (`data/keys/server.private.pem` matches the key in `tools/rpcs3/dso.yml`), copy the shipped patch into RPCS3's `patches` folder under the name `imported_patch.yml`:

```sh
# Windows: the patches folder sits next to rpcs3.exe
copy tools\rpcs3\dso.yml C:\path\to\rpcs3\patches\imported_patch.yml

# Linux
cp tools/rpcs3/dso.yml ~/.config/rpcs3/patches/imported_patch.yml
```

**Without the project key pair**, generate a key pair and build `imported_patch.yml` from it. The patch covers both v1.00 and v1.10:

```sh
./dsotool keygen --out data/keys --exponent 3
./dsotool ps3-patch --key data/keys/server.public.pem \
    --ppu-hash PPU-efd8e00902c586ebf88f5c97dcbdfe27bdce3bcc --vaddr 0x17FB338 > imported_patch.yml
./dsotool ps3-patch --key data/keys/server.public.pem \
    --ppu-hash PPU-e2da49d8c8b32cdddd8639ca215b6b5c00ff64b0 --vaddr 0x186E100 | tail -n +2 >> imported_patch.yml
```

Copy the resulting `imported_patch.yml` into the `patches` folder as above.

Copying replaces any existing `imported_patch.yml`. If other patches are already imported, append the Dark Souls II entries to that file instead.

Then, in RPCS3, right-click Dark Souls II → **Manage Game Patches**, and enable the **login RSA key** entry for the installed game version. Leave the **calibration RSA key** entries disabled: replacing that key breaks verification of FromSoftware's calibration files.

If `data/keys/server.private.pem` does not exist at first start, the server generates a new key pair. That key does not match any existing patch, so create or copy the key pair before starting the server.

### 5. Configure RPCS3 networking

On every RPCS3 machine, open **Configuration → Network** and set:

| Setting | Value |
|---|---|
| Network status | `Connected` |
| PSN status | `RPCN`, signed in to an RPCN account |
| IP/Hosts switch | `frpg2-ps3-ope.fromsoftware.jp=SERVER_IP&&frpg2-ps3-internal.s3-website-us-west-2.amazonaws.com=SERVER_IP` |

Replace `SERVER_IP` with the value of `DSO_SERVER_ADVERTISE_ADDRESS`. RPCS3 separates entries with `&&`, not `&`.

### 6. Start the server

```sh
./dsoserver
```

The startup line reports the game, the advertise address, the ports and `pubkey_fp`, a fingerprint of the public key the server loaded. On Linux, ports 80 and 53 are privileged; allow them with:

```sh
sudo sysctl -w net.ipv4.ip_unprivileged_port_start=53
```

If the bootstrap service cannot bind port 80, it logs an error and the rest of the server keeps running. Clients then stay offline.

Allow the ports from the [Requirements](#requirements) table through the server machine's firewall.

### 7. Check the handshake

With the server running, drive a login and auth handshake from the server machine:

```sh
./dsotool authcheck
```

A working server prints the game address, the auth token and the session key. The game address must equal `DSO_SERVER_ADVERTISE_ADDRESS`.

### 8. Go online

Boot Dark Souls II in RPCS3, load a character and choose to play online. The server log shows, in order, the bootstrap requests for `contents_0101.bin` and `regulation_0101.bin`, the login and auth connections, and the game session. A banner appears in the upper left if `DSO_MANAGEMENT_TEXT` is set.

Repeat steps 4 and 5 on the second machine. Both clients then see each other's messages, signs and ghosts.

## Configuration

`dso.env.example` documents every setting. The ones that change behaviour in game:

| Setting | Effect |
|---|---|
| `DSO_CALIBRATION_VERSION` | Serve another calibration in place of 0101, e.g. `0107`. The game checks only on a cold start from the XMB. |
| `DSO_SCHEDULE_FILE` | Enable the Majula event chest and obelisk. `config/schedules/majula-events-schedule.json` reproduces the 2014 history. See [`docs/worn-writing.md`](docs/worn-writing.md). |
| `DSO_EVENT_SCHEDULE_MODE` | `dates` matches the schedule against the wall clock; `rotation` loops it. |
| `DSO_REGULATION_PUSH_VERSION_REQUIRED` | Version gate for the resource push that drives the chest and obelisk; must equal the version of the calibration the client has loaded, read from the title screen's "Calibrations X.YY": 1.01 → `10100`, 1.15 → `11500`. A wrong value makes the client ignore every push. |
| `DSO_MANAGEMENT_TEXT` | Post-login banner text. Empty disables it. |
| `DSO_MATCHMAKING_FILTERS` | Soul Memory, covenant and area filtering. On by default. |
| `DSO_BELL_BROADCAST` | Relay belfry bell tolls to other players. On by default. |
| `DSO_LOGGING_LEVEL` | `debug`, `info`, `warn` or `error`. |

Persistent state lives in `data/dso.db` (SQLite): blood messages, the death counter, players, characters and rankings.

## Troubleshooting

| Symptom | Cause |
|---|---|
| Server logs `decrypt: crypto/rsa: decryption error`; the game hangs on login | The RSA patch is not applied. The patch is keyed to the executable hash, so check that the entry for the installed game version is enabled. |
| The game says it cannot connect and stays offline | The bootstrap HTTP request failed: port 80 is not bound, the IP/Hosts switch is wrong, or the calibration files are missing. The server logs every bootstrap request. |
| Login and auth succeed, then no game traffic arrives | `DSO_SERVER_ADVERTISE_ADDRESS` is not reachable from the client. |
| Clients drop with `unknown or expired auth token` | The server restarted. Auth tokens are held in memory, so a restart drops every client. For about 45 s after a restart, the client keeps retransmitting on its old connection and going online fails even though login and auth succeed; retrying during that window does not help. Return to the main menu and go online again after that; the next attempt connects. |
| The game reports `failed to obtain calibrations` after the server logs only `contents_0101.bin` | The calibration RSA key patch is enabled, so the client rejects FromSoftware's signature. Enable only the login RSA key entry (step 4); the calibration key patch is only for self-signed calibrations (`tools/calibration/calibration.py`). |
| A calibration other than 0101 does not apply | The game checks for a calibration only on a cold start from the XMB, and writes it only on a clean exit. 0114 crashes on a v1.00 install. |
| Blood messages, signs or arena searches never complete | An earlier request is still unanswered; the client will not open other online menus until it gets a reply. Check the log for `game: no handler, not replying` or `game: message handler failed`. |

## Repository layout

| Path | Contents |
|---|---|
| `cmd/dsoserver` | The server. |
| `cmd/dsotool` | Operations tool: `keygen`, `ps3-patch`, `authcheck`, and capture analysis (`corpus`, `corpuscheck`, `fieldstats`, `responsesync`, `decodecap`, `verifykey`). |
| `internal/` | Server library: crypto, reliable-UDP transport, services, persistence. |
| `proto/` | Protobuf schemas. `internal/proto/` is generated from them. |
| `config/schedules/` | Event schedule for the Majula chest and obelisk. |
| `tools/` | RPCS3 patch, calibration and game-data scripts, Windows memory tools. Not part of the server build. |
| `docs/` | Protocol, feature and file-format documentation. |
| `tasks/` | Investigation notes, including refuted hypotheses. |

## Documentation

| Document | Contents |
|---|---|
| [`docs/STATUS.md`](docs/STATUS.md) | What is proven live, what is open, and the next steps. |
| [`docs/features.md`](docs/features.md) | Every in-game online feature mapped to its opcodes and implementation. |
| [`docs/protocol-map-ps3.md`](docs/protocol-map-ps3.md) | The PS3 protocol, derived from disassembly. Authoritative for this client. |
| [`docs/protocol-map.md`](docs/protocol-map.md) | The PC protocol (Scholar of the First Sin). Differs from PS3 in several places. |
| [`docs/ps3-vs-pc.md`](docs/ps3-vs-pc.md) | Confirmed PS3/PC differences. |
| [`docs/regulation-format.md`](docs/regulation-format.md) | Calibration and regulation file format. |
| [`docs/regulation-push.md`](docs/regulation-push.md) | The `0x038B` resource push and adding a new patchable resource. |
| [`docs/worn-writing.md`](docs/worn-writing.md) | The Majula obelisk text. |
| [`docs/calibration-urls.md`](docs/calibration-urls.md) | Every published calibration, with URLs and hashes. |
| [`docs/proto-kaitai/`](docs/proto-kaitai/) | Kaitai Struct specs of the wire framing, per platform. |

Where `proto/` disagrees with the PS3 client, [`docs/proto-kaitai/ps3/`](docs/proto-kaitai/ps3/) and [`docs/protocol-map-ps3.md`](docs/protocol-map-ps3.md) are correct.

## Development

```sh
make build        # go build ./...
make test         # go test ./...
make vet
make fmt
make proto        # regenerate internal/proto (requires buf and protoc-gen-go)
make proto-check  # fail if regeneration changes internal/proto
```

Tests that read files extracted from the retail game (`data/`, `calibrations/`) skip when those files are absent.
