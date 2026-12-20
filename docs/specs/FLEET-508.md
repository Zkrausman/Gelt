---
ticket: FLEET-508
scope: Paper execution and shadow accounting
status: draft
activation: false
---

# Exact Paper and shadow values

Use exact decimal input, persistence, arithmetic and comparisons for execution
prices, quantities, balances, reservations, fees, P&L and loss limits. Accept
legacy decimal numbers and quoted decimals without a binary intermediate.
Preserve optional missing values. Ignore harmless metadata while retaining
strict order, control and risk schemas. Reject invalid amounts, unsupported
precision and sub-cent order limits. No external decimal dependency.

## Changed files and boundaries

- `internal/money/decimal.go` uses immutable canonical values and stdlib
  `big.Rat`. Terminating values serialize as JSON numbers. For nonterminating
  simulated quantities, allocations and derived amounts, persist a reduced
  fraction string such as `"1/3"` to avoid rounding a reservation or fill.
  Legacy readers restricted to JSON numbers cannot consume those new strings.
  Inputs and canonical values are bounded at 4096 characters, exponents at
  three digits and magnitude at the legacy finite reporting limit.
- `pkg/broker/{alpaca_paper_order,telemetry}.go` and
  `pkg/robinhood/mcp.go` retain quote and balance digits. Contract counts
  remain integral. Only validated cent prices reach order wire formatting.
- `pkg/shadow/{shadow,ensemble,daemon,recorded_status,evaluator,promotion_engine,monte_carlo}.go`
  and `pkg/config/app_config.go` carry exact allocations, fills and totals.
  Monte Carlo samples, strategy ratios, indicator inputs and presentation
  remain statistical or display values. Adapter changes in `pkg/macro/macro.go`,
  `cmd/orchestrator/bridge.go`, `pkg/server/server.go` and `cmd/gelt/main.go`
  preserve those consumers.
- `pkg/shadow/{paper_runner,paper_runner_control,lockout}.go` and
  `cmd/gelt/{scan_spreads,shadow_runner,shadow_runner_paper,shadow_runner_payoff}.go`
  use original quote digits and OCC strikes for bounded expiration loss.
  Exact equity changes at final preflight block submission. Legacy crypto
  replay keeps its separate API and rejects lossy control reads.
- `cmd/gelt/{shadow_status,shadow_metrics}.go`, matching Go tests, the
  tagged BTC market test and `scripts/{diff_guard,test_diff_guard}.py`
  exercise replay and guard the BTC command against new float64 usage.

## Offline evidence and acceptance

Run `go test ./...`, `go test -race ./...`, the tagged
`go test -race -tags=gelt_btc_paper ./cmd/gelt-btc-paper`, vet, build,
new-findings lint, govulncheck and both guard commands. Exact-cap admission
at 90 and 100 must reject an additional 0.000001 or 0.00000000000000000001.
After subtracting 0.000000520 BTC from 0.000207901, selling 0.000000134
must preserve 0.000207247 and one more billionth must be refused.
Mixed number and string rows in an isolated journal produced 0.3 through
`gelt shadow-metrics` and 0.30000000000000000001 through
`gelt shadow-status --json`. These are synthetic results. No provider
calls, spend, deployment, mode changes, rehearsal or merge are authorized.
