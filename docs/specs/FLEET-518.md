---
ticket: FLEET-518
scope: Offline M36 replay inspection
evidence: synthetic
activation: false
---

# Multi-Strategy Replay Viewer

Set `GELT_REPLAY_FILE` before constructing the telemetry server. Use a
regular file produced by the [FLEET-514 CLI](../../cmd/gelt-books-fixture/REPLAY.md).
Select Replay in any dashboard theme or GET `/replay`. Each request reads
only that configured path. Anyone with telemetry access can see the
rendered fields. Use only offline exports suitable for that audience.

The Go template escapes input and runs without scripts, polling or external
resources. Books join lifecycle rows by strategy ID. Manual pause is
independent of stage. The floor is the exported reserve invariant, with a
warning for a missing or different value. The export provides no restart
verdict. Transition source and breach are shown as supplied. Missing
timestamps remain unavailable. No journal, auth, broker or control changes.

## Files and offline checks

- `pkg/server/server.go`, `replay.go` and `replay.html` register and render
  the page. `pkg/server/web/theme_{blueprint,cyberpunk,glass,retro}.html`
  add navigation.
- `pkg/server/replay_test.go` and `pkg/server/testdata/replay.json` exercise
  the registered route with three reordered books, Stop, one gap event,
  one demotion, an inert script string, a fraction and a large integer.
  Run `go test ./pkg/server/...`. Missing configuration or file returns
  the empty page. Invalid exports return 422, over 4 MiB returns 413,
  read failures return 500 and other methods return 405.
- `docs/specs/FLEET-518.md` records the configuration and test scope.

The review regression reproduced HTTP 200 for an omitted history member.
Require both `Gaps` and `Transitions`. Explicit null remains a valid empty
history as emitted by #332.
