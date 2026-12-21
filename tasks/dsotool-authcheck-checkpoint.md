# dsotool authcheck checkpoint

**2026-12-19.** Added during Phase 1 to record the correct invocation for the DoD checkpoint that
every remaining phase re-runs.

**2026-12-20.** The checkpoint driver moved from a standalone command into `dsotool` as the
`authcheck` subcommand; this doc was renamed accordingly (see git history for the old name).

## The port oddity

The OO redesign plan says `127.0.0.1:50050`. That is the **PC / Scholar of the First Sin** login
port (`docs/ps3-vs-pc.md:42`). The server's **default** login port for **PS3 / original Dark
Souls 2** is **50011** (`internal/config/config.go:248`).

The old standalone command's `-login-addr` flag default was `127.0.0.1:50050` (the PC port), so it
mismatched the server default. `dsotool authcheck` fixes the default to `127.0.0.1:50011`. The
invocation against a running server:

```sh
go run ./cmd/dsotool authcheck -login-addr 127.0.0.1:50011 -public-key data/keys/server.public.pem
```

(`-login-addr 127.0.0.1:50011` is now the flag default and can be omitted; `-public-key` also
defaults to that path. Flags are defined in `cmd/dsotool/authcheck.go`.)

Expected output: `OK login+auth complete` with game address, token, and key.

The server log shows the full handshake sequence: login → service-status → auth-complete.

## Why

- The repo targets **PS3 / original Dark Souls 2** (our client), not PC.
- `internal/config/config.go:248` sets login port 50011 as the PS3 default; 50050 is the PC reference default
  port (`docs/ps3-vs-pc.md:42`).

## Every phase

This checkpoint runs in every remaining phase's definition of done. The command is
`dsotool authcheck` (or `go run ./cmd/dsotool authcheck`).