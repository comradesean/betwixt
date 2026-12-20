# dsoclient checkpoint

**2026-12-19.** Added during Phase 1 to record the correct invocation for the DoD checkpoint that
every remaining phase re-runs.

## The port oddity

The OO redesign plan says `127.0.0.1:50050`. That is the **PC / Scholar of the First Sin** login
port (`config.go:247`, the PC constant). The server's **default** login port for **PS3 / original
Dark Souls 2** is **50011**.

`dsoclient`'s own `-login-addr` flag default (`cmd/dsoclient/main.go:18`) is `127.0.0.1:50050`, so
it mismatches the server default. The correct invocation:

```sh
dsoclient -login-addr 127.0.0.1:50011 -public-key data/keys/server.public.pem
```

Expected output: `OK login+auth complete` with game address, token, and key.

The server log shows the full handshake sequence: login → service-status → auth-complete.

## Why

- The repo targets **PS3 / original Dark Souls 2** (our client), not PC / DS3OS.
- `config.go:247` sets login port 50011 as the PS3 default; 50050 is the PC/DS3OS port.
- `dsoclient`'s flag default (50050) is for PC/DS3OS and does not match the server default for PS3.

## Every phase

This checkpoint runs in every remaining phase's definition of done. Correct invocation:
`-login-addr 127.0.0.1:50011`, not the flag default.