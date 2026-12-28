---
ticket: FLEET-785
issue: https://github.com/Zkrausman/Gelt/issues/582
base: 37e5ac492e3e34a746d0d2a82cbf255025fa794e
scope: Offline venue realism report on normalized synthetic JSONL
tier3_locked: true
holdout_accessed: false
---

# Shadow and Paper fill divergence

Build with `go build -tags=gelt_btc_paper ./cmd/gelt-btc-paper` on Linux.
Run `./gelt-btc-paper --audit-paper-drift shadow.jsonl paper.jsonl [THRESHOLD_BPS]`.
The optional CLI threshold must be positive. Omit it for 10 bps. The Go API
uses a zero threshold for the same default.

## Input contract

Provide two distinct regular files, each at most 4 MiB, with nonhidden
`.jsonl` filenames and no final symlink. Each line must be a single JSON
object under 64 KiB. Supply normalized 1x shadow decisions first and observed
Paper fills second. Aggregate partials to one fill per decision before use.
The caller selects the 1x scenario. The report cannot establish provenance
from normalized rows or read a raw broker export.

Example shadow row

```json
{"idempotency_key":"buy-1","symbol":"BTC/USD","side":"buy","decision_price":"100","fill_price":"100.1","fee_bps":"10.01"}
```

Corresponding synthetic Paper row

```json
{"idempotency_key":"buy-1","symbol":"BTC/USD","side":"buy","fill_price":"100.25","fee_bps":"12.5"}
```

- Require a symbol, lowercase buy or sell, a positive fill price and an
  explicit nonnegative fee rate. Use exact decimal values or strings.
- Use a unique `idempotency_key` or a unique symbol, `bar_utc` and side
  within the same optional `strategy_id`. Match strategy exactly, including
  omission. Bar time is RFC3339 UTC ending in Z with nanosecond precision
  or coarser. Equivalent fractional seconds match. A tuple can bridge a
  missing key. Conflicting identifiers or reuse of a decision fail closed.
- Supply the shadow `decision_price` midpoint for execsim parity. Paper
  may repeat it exactly. If omitted on both sides the shadow fill price
  is the benchmark. Normalize each fee to 10,000 times its USD amount
  divided by that benchmark times the respective filled quantity.
- Unknown, duplicate or invalid fields, empty streams, duplicate fills,
  missing shadow intents and invalid arithmetic fail the whole audit.
  The CLI writes a fail-closed JSON object and exits 1. Unpaired shadow
  intents contribute only to `unmatched_shadow`. Success exits 0 even
  when demotion is recommended.

## KPI and recalibration

In Paper input order, measure Paper price minus shadow price in benchmark
bps, reversing the sign for sells. Add Paper fee bps minus shadow fee bps.
Positive slippage means Paper was costlier. Report signed and absolute
values for all three components. Take the median of the absolute totals,
averaging the two middle values for even counts. Compare exact decimals
before displaying 12-place WireDecimal strings. Values very close to the
threshold can display identically on opposite sides of the trigger.

Only a strict breach produces `SLIPPAGE_DRIFT` and
`DEMOTE_SLIPPAGE_DRIFT`. For each symbol the suggested increase to its
one-way spread floor is the positive part of its median signed price
difference in bps. This excludes fee drift and never lowers a floor.
The report changes no configuration, lifecycle, order, Stop or account
state. Owner BTC inventory and spend limits remain untouched.

## Files and evidence

- `internal/observer/paper_drift.go` and `internal/observer/paper_drift_test.go`
  implement and exercise matching, arithmetic and execsim parity.
- `cmd/gelt-btc-paper/main_linux.go` routes this exact flag before credential
  or state setup. `cmd/gelt-btc-paper/drift_report_linux.go` and
  `cmd/gelt-btc-paper/drift_report_linux_test.go` handle bounded input,
  JSON output and dispatch tests. This spec is `docs/specs/FLEET-785.md`.
- A compiled run combined the example's 17.49 bps with a synthetic sell
  at 9 bps. Median absolute drift was 13.245 bps and the suggested BTC/USD
  adjustment was 12.5 bps. Linux strace recorded zero network calls and
  no credential or state file access.
- Independent Python Decimal calculations matched all six values on each
  of 200 shuffled synthetic pairs, the 13.432771309907 bps median and three
  symbol adjustments. Replaying the same inputs reproduced the report.
  Duplicate and unknown Paper decisions at line 201 both exited 1 with
  no partial results. The research suites passed 122 unittest and 103
  paper2agent tests.
- TestArchitecture passed with zero new islands or layer inversions and
  zero M1, M2 and W findings. FLEET-748 had parked all observer sources.
  Activating the requested package adds one reachable package, changing
  48/49 to 49/50. All 48 previously reachable packages remain connected.
  The only island remains pkg/server/auth. The literal count in #582
  differs from the measured count.
