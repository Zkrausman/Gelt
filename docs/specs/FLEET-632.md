---
ticket: FLEET-632
title: Loopback Terminal Cobalt preview
base: 347211bdc466cafaaeb016daafc9c70e087ad3cb
scope: read-only offline exports
activation: false
---

## Usage

From the checkout root, with only synthetic exports selected:

```sh
GELT_PAPER_JOURNAL_DIR='' go run ./cmd/gelt-shadow-fleet -op serve-cobalt -addr 127.0.0.1:0
```

Open the printed loopback URL. Port zero requests an ephemeral port.
Omitting `-addr` selects `127.0.0.1:8090`. Only `127.0.0.1`, `[::1]`
and `localhost` with a numeric port are accepted. The last binds to IPv4
loopback directly. Use Ctrl+C or SIGTERM to close streams and stop.

## Inputs and boundaries

- `cmd/gelt-shadow-fleet/operator.go` dispatches the offline mode before
  legacy parsing. It accepts optional startup paths only.
- `cmd/gelt-shadow-fleet/serve_cobalt.go` mounts the existing operations
  console at `/`. Its `/api/state`, `/events` and strategy views use
  `-fleet` (fleet export), `-lifecycle` (locked snapshot) and `-research`
  (funnel JSON). The daily `/api/v1/digest` uses the same inputs plus
  `-store` (offline JSONL export). It never opens a database. Missing
  sections are unavailable. Malformed digest inputs return HTTP 422.
- `pkg/server/cobalt_journal.go` exposes the bounded journal reader at
  `/api/v1/paper-journal` via an explicit-path constructor. The CLI takes
  `-paper-journal` before `GELT_PAPER_JOURNAL_DIR`, captured once at startup.
  Use an absolute directory containing a single offline window export.
  There is no default. Linked paths and the private Paper directory remain
  excluded. HTTP requests cannot select another source.
- The preview accepts GET and HEAD. Other methods return 405. Host must
  match the listener or localhost on its port. The preview uses the
  isolated console, with no telemetry, account, control or auth routes.
  No UI assets, broker wiring or lock policy changed.

## Verification

`cmd/gelt-shadow-fleet/operator_test.go` exercises the CLI, loopback allowlist,
synthetic exports, journal projection, host and method handling, bodyless
HEAD and cancellation by SIGINT and SIGTERM during an open event stream.
Tests use temporary paths, HTTP recorders and ephemeral loopback only.

```sh
go test -p 2 -race -count=1 ./cmd/gelt-shadow-fleet/... ./test/archcheck
go test -p 2 -race -count=1 -run '^TestJournal' ./pkg/server
go test -p 2 -v -count=1 -run '^TestArchitecture$' ./test/archcheck
```

Focused checks passed on Go 1.26.12. M1, M2, W and 17 were zero.
Reachability stayed at 35/44 with nine existing islands and no new ones.
The unrelated L finding remained at one. No command binary was added.
