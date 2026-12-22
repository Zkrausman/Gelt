---
ticket: FLEET-629
title: Exact risk configuration percentages
base: f47f8bf8b4b16b9af6c83d1148d312965f7c7e30
scope: RiskConfig and legacy risk limits
---

## Scope and invariants

- `pkg/config/app_config.go` stores the position and default stop percentages as
  `money.Decimal`. Initialization uses 20 and 3. The existing decimal codec
  accepts JSON numbers and decimal strings. Loading rejects negative percentages.
  Zero or omitted settings retain the existing fallback behavior.
- `pkg/risk/risk.go` checks validity, positivity and the test account's 20%
  ceiling before converting at the legacy output boundary. Full accounts
  retain their uncapped positive override. If the legacy position value would
  round up when read by ValidateTrade, use the preceding float so a position
  above the configured limit cannot pass. An invalid in-memory position
  decimal blocks full-account validation. The test account retains its 20%
  fallback. Invalid or underflowed stops do not replace defaults. Adaptive
  stops prefer symbol, then class, then configured default, then built-in.
- `pkg/config/app_config_test.go` uses temporary homes for initialization,
  numeric and string round trips, precision and invalid input.
- `pkg/risk/risk_test.go` covers exact boundaries, trade admission, nonfinite
  inputs, stop fallback and precedence.
- `docs/specs/FLEET-629.md` records scope and verification. No server,
  architecture rule, dependency or operational setting changes.

## Offline evidence

Go 1.26.12 with GOPROXY=off, GOFLAGS=-buildvcs=false, GOMAXPROCS=2 and
disk GOTMPDIR. The race suite ran under the shared heavy-test lock.

```sh
go test -p 2 -race -count=1 ./pkg/config/... ./pkg/risk/... ./pkg/server/... ./test/archcheck
go test -p 2 -v -count=1 -run '^TestArchitecture$' ./test/archcheck
```

Both passed. M2 fell from 5 to 3. All remaining M2 findings are
TradeRecord writes in `pkg/robinhood/sandbox.go:41-43`. M1, W and 17
remained zero, with 35/44 packages reached, nine existing islands and
`new=[]`. The unrelated L finding remained at one.
