# Dispatch characterization — what the walk pins, and what it cannot see

**Status: all phases complete.** The OO redesign this note tracks shipped in full: the registry
fold, the typed `Opcode` with `String()`, and the inlined dispatch are all in the tree. The phase
labels and future tense below are the historical record of what each phase pinned and verified.

**2026-12-19. Phase 0 of the OO redesign** (plan in `tmp/oo-redesign-plan.md`, gitignored — this
note is the durable record). Phase 1 will merge the 66-case `dispatch` switch (boot.go) and the
`handledOpcodes` silence map into a single registry. Before that merge,
`internal/server/game/dispatch_characterization_test.go` pins the routing as it stands today:
`TestDispatchRoutingCharacterization` walks every routed opcode against a golden map of all 66
observed outcomes; `TestHandledOpcodesAreAllDispatched` pins the sync invariant (every key of the
map is also a case in the switch). Both survived a whole-phase mutation battery — every mutation
was caught.

## Method

Per opcode: a fresh in-memory store, a fresh `Service`, a discarding rudp session; an empty
payload through `Service.dispatch`; the outcome classified as reply (with length and wire-format
validity), silent, unhandled, or error — plus `handledOpcodes` membership recorded per opcode
(`inSilenceMap`). The enumeration is opcodes_test.go's `dispatchedOpcodes`, the source reader over
the switch's case labels.

## What the walk cannot see (phase-review dispositions)

1. **The walk mirrors `handleMessage`'s tri-state; it does not call it.** It calls `dispatch`
   directly and re-implements handleMessage's classification order (error → reply → silence map →
   unhandled) in `walkDispatch`. A refactor that changed handleMessage's tri-state logic alone
   would not be caught. **Phase 1 must extend the walk to call handleMessage, or otherwise pin that
   contract as unchanged.**
2. **`broadcastBellToll` reads `s.sessions` unlocked** (bell.go:431). Safe today: `New` (game.go:136)
   spawns no goroutines and the walk's sessions map is empty, so the loop iterates zero times.
   **Latent** if a future change registers sessions during the walk.
3. **66 stores/sessions accumulate until the test function ends** — `t.Cleanup` is per-test-function,
   not per-iteration. Verified harmless: `rudp.Session` spawns no goroutines, no leak.

## Why the golden map has its shape

4. **58 of 66 handlers fail `proto.Unmarshal` (RequiredNotSet) on an empty payload** before any
   handler logic runs — the request messages are proto2 with required fields (the schema comes from
   the PC/SOTFS reference). Only 8 opcodes show their true outcome on an empty payload: 6 reply
   (four probes at length 0; two counters at length 2) and 2 silent (RingBell, KillEnemy). This is
   the design rationale for the golden map's `error` kind and the `inSilenceMap` field. The error
   text is deliberately not pinned — that would be handler behavior, not routing.
5. **13 of the 15 `handledOpcodes` members are error-masked**; their membership is observable only
   via `inSilenceMap`. Mutation-tested: dropping such a member flips `inSilenceMap` alone and the
   test still fails — the registry fold is caught in both directions.

## Oddities worth knowing

6. **Two handler validations are unreachable with empty payloads but reachable in production.**
   `opRequestWaitForUserLogin`'s empty-account-id check (boot.go:259) never runs on an empty
   payload because `psn_id` is proto-required (proto/DS2_Frpg2RequestMessage.proto:72);
   `opRequestGetAnnounceMessageList` likewise (`max_entries` required, proto:116). Both checks ARE
   reachable in production: an explicitly-encoded empty string satisfies `required` (tag plus a
   zero-length value), so the client can trip either check. The walk's error for these two is a
   parse failure, not the validation failure.
7. **Why RingBell and KillEnemy are silent** — verified true outside the test:
   `RequestNotifyRingBell` is all-optional (proto:1118-1121), so an empty payload parses fine;
   `RequestNotifyKillEnemy`'s required fields sit inside a `repeated group` (proto:466-471), where
   zero occurrences is valid. `handleNotifyRingBell` returns nil, nil on both parse paths
   (bell.go:146-165: the unmarshal-failure path warns and returns nil, nil; the success path
   broadcasts and returns nil, nil).
8. **Coverage caveat:** the package declares 68 `op*` constants and routes 66.
   `opPushManagementText` (0x0389) and `opPushRegulationFileUpdate` (0x038B) are server→client
   PushMessageId values carried on outgoing pushes — correctly unrouted. The golden map is not full
   declaration coverage; do not read it as such in Phase 1.

## Phase 1 outcome

**2026-12-19.** The 66-case switch and `handledOpcodes` silence map are now one opcode registry.
Three obligations discharged:

- **Walk calls handleMessage:** `TestDispatchRoutingCharacterization` now invokes `handleMessage`
  rather than mirroring its tri-state logic in `walkDispatch`. The phase-review concern about a
  refactor that changes only `handleMessage`'s tri-state logic is resolved — the walk sees the real
  dispatch path.

- **Unhandled-branch probe:** `TestUnhandledOpcodeStaysUnhandled` pins that opcode 0x0389
  (`opPushManagementText`, a server→client push constant) remains unregistered in the new table and
  yields `(nil, false)` when walked through `handleMessage`. If a future phase ever routes 0x0389
  (it should not; it is an outgoing push), this probe fails by design — intentional, not a
  regression.

- **Enumeration test retired:** `TestHandledOpcodesAreAllDispatched` is gone. The sync invariant it
  guarded (every key of the golden map is also a case in the switch) is now structural: there is one
  registry, one lookup. The enumeration in `opcodes_test.go` is registry-based; the regex
  source-parser over `boot.go` case labels is deleted.

Diagnostic readability is hex-only until Phase 2's optional `Opcode.String()`. The `opcodeName`
helper is gone (hex-only in failure messages); adding it back would require a parallel
`uint32→string` map (a drift-prone structure the registry fold just eliminated). A Phase 2 typed
`Opcode` with a `String()` method would restore names cleanly.

**Superseded — Phase 2 shipped.** `Opcode` is now a typed `uint32` with a `String()` method
(`opcode.go`), and the drain logs render opcodes through it. Names came back without the parallel
map, as this paragraph anticipated.

An optional "expose registered opcode set" accessor (for corpus tooling) is deferred to the first
real consumer — no caller exists today, so no interface is defined speculatively.

## Phase 5 outcome

**2026-12-19.** The `Service.dispatch` middleman (added in Phase 1 as a one-lookup delegation) is
inlined into `handleMessage`. The fold removes the second `s.routes` read and the zero-value
reasoning it forced on the unregistered branch; the tri-state contract (miss → `(nil, false, nil)`;
hit → error/reply/silent classification) survives untouched. The characterization walk already
pinned `handleMessage` — the entry point `drain` actually uses — so the deletion changed nothing in
the test's ability to catch routing regressions. That was the test: deletion is the honest test of
whether each abstraction earned its place.