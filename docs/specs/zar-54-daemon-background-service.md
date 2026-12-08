---
type: spec
title: "[Daemon] Background Shadow Trading Service & Telemetry Persistence"
ticket: ZAR-54
status: implemented
---

# ZAR-54: Background Shadow Trading Service & Telemetry Persistence

## Overview
The `gelt shadow daemon` command runs the configured shadow engine in the
background. This specification describes its daemon status and telemetry file
persistence. It does not claim a Robinhood connection or external telemetry
service.

## Architecture

### Daemon Struct (`pkg/shadow/daemon.go`)
The `Daemon` struct wraps the `shadow.EnsembleEngine`. It orchestrates execution and handles lifecycle events.

- **`RunBackground(ctx context.Context)`**: Initiates the background polling loop. It registers handlers for OS signals (`SIGINT`, `SIGTERM`) to trigger a graceful shutdown of the engine by canceling the context.
- **Cycle Tick**: On each completed engine cycle, the daemon's `publishCycle`
  callback writes telemetry JSON and then publishes the matching local status
  file. Neither write makes a network request.

### Daemon Status Schema
The daemon's health and cycle metrics are persisted locally in
`~/.gelt/daemon/status.json` in a readable JSON format:

```json
{
  "status": "RUNNING",
  "cycle_number": 42,
  "last_scan_time": "2026-07-30T09:45:00Z",
  "total_deployed": 1250.50,
  "pid": 10243
}
```

This file acts as a lightweight communication layer between the background daemon and foreground CLI queries.

### CLI Interface (`cmd/gelt/main.go`)
- **`gelt shadow daemon [--interval=15m]`**: Parses the interval, instantiates the `Daemon`, and blocks on `RunBackground` until interrupted.
- **`gelt shadow status`**: Reads `status.json` from `~/.gelt/daemon` to report the running state, PID, cycle metrics, and total deployed capital to the console.

## Telemetry Persistence
`Daemon.publishCycle` calls `writeTelemetry` before publishing the matching
daemon status. The `syncTelemetry` wrapper documented in this historical spec
has been removed; it had no callers. The active writer stores
`EnsembleResult` JSON as `shadow_telemetry.json` in the directory selected by
`telemetryPath`: `GELT_BEADS_BRAIN_PATH` when set, `$HOME/.gelt/telemetry`
otherwise, with `.gelt/telemetry` relative to the current working directory if
`os.UserHomeDir` fails. The writer does not make a network request or call an
external knowledge-base service.
