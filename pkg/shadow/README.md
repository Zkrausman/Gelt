# Gelt Shadow Trading Engine (`pkg/shadow`)

The `pkg/shadow` package provides parallel paper forward-testing ("Shadow Trading") for inactive Gelt Trading Plans.

## Architecture

```mermaid
graph TD
    CLI["cmd/gelt/main.go"] --> Engine["pkg/shadow/shadow.go"]
    Engine --> Store["~/.gemini/gelt_shadow_journal.json"]
    Store --> Leaderboard["gelt shadow (Performance Leaderboard)"]
```

## Features

- **Parallel Evaluation**: Non-active Trading Plans evaluate market data side-by-side with live trading on every 15-minute cycle.
- **Paper Fills**: Virtual positions are opened and closed with dynamic ATR trailing stops.
- **Real-Time Performance Leaderboard**: Displays Win Rate, Total PnL ($), Profit Factor, Average Win / Average Loss ($), and Max Drawdown ($) comparing live trading against candidate shadow plans.

## Offline analytical observations

`gelt shadow-cycle --dry-run REPORT.json STATUS.json` appends an immutable
caller-supplied M29 or M30 analytical observation to
`~/.gelt/journals/shadow_journal.observations.json`. It uses the package's
locked, durable JSON replacement path; the existing trade journal and SQLite
trade/cache tables do not model these observations. The observation sidecar
retains the report, content digest, supplied observation time, and explicit
risk/circuit-breaker status. A deterministic ID makes an identical replay
idempotent and prevents replacement by changed content.

`AppendShadowObservation` is a storage API: it checks record identity,
provenance shape, and bounds, but it does not recompute analytical results.
Callers must validate M29/M30 values before appending. The `shadow-cycle`
command performs that validation by rederiving M29 from its preserved source
page or recomputing M30 from its nested M29 report and explicit structure
input before it writes the sidecar.

`shadow-status` and `shadow-metrics` report observation counts separately from
trade P&L and slippage. They do not interpret supplied statuses, infer missing
values, or treat observations as fills, account telemetry, risk decisions, or
performance.
