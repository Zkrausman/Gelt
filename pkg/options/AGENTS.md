# Options boundaries

Layer 1 (`pkg/options`) owns pure contract validation and risk limits.
`offlinefixture` takes constructed quotes and model observations. No I/O,
broker calls, account access or imports from the shadow replay layer.

Layer 2 (`internal/options`) owns the spread book and snapshot replay.
Follow [entry](../../internal/options/snapshot_adapter.go),
[replay](../../internal/options/replay_snapshots.go) and
[book](../../internal/options/book.go). Keep all
shadow prices, fees, cash and P&L exact with `money.Decimal`. Zero
`float64` conversions in that path. Existing Layer 1 floating-point model
fields are separate from the ledger.

- Open only at 14–45 DTE. Watched 1–13 DTE quotes may support exits only.
- Require `close_dte >= 2` and below 45 for snapshot replay. Force exit
  at natural prices on the first observation at or below that threshold,
  or the final observation if earlier. Never infer fills for missing days.
- Reserve four leg fees. Treat `indicative` quotes as simulation inputs.
  Preserve `options_live_unlock_usd: "2500.00"`, `tier3_locked: true` and
  `ROUTE_SHADOW_ONLY`. The reference amount grants no trading authority.

Run from repository root under the shared heavy-test lock:

```sh
go test -race -p 2 ./pkg/options/... ./internal/options/...
```
