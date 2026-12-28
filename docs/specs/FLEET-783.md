---
ticket: FLEET-783
issue: https://github.com/Zkrausman/Gelt/issues/580
base: d0d07b3add3de6d5c0ba20330b9bf7bea633a317
scope: Offline indicative vertical spread and fee stress
tier: 1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
options_live_unlock_usd: "2500.00"
evidence: synthetic
holdout_accessed: false
---

# Small-account vertical viability

**Recorded result unavailable.** No recorded corpus with trusted clocks
and standard contract attestations was supplied for this run. The fixture
below tests the estimator. It supplies no evidence of fills or live
viability. The $2,500 live gate stays locked for every verdict.

## Run offline

```sh
gelt-shadow-fleet -op evaluate-options-viability -dir "$SERIES" \
  -observed-at-file "$CLOCKS" -contract-terms-file "$TERMS" \
  -fee 0.50 -close-dte 7 -max-collateral-usd 75 -out "$NEW_REPORT"
```

Use clean absolute paths, private 0700 directories outside Git and owned
single-link 0600 files. Keep sidecars and the new destination outside the
snapshot directory. A successful run publishes one 0600 receipt with an
atomic no-replace rename and echoes the identical JSON to stdout. Use a
new name for each run. Omit the cap for $75 (15% of $500), or choose
$50, $75 or $100. The positive per-leg contract fee and integer close DTE
from 5 through 14 are required. The example fee is synthetic.

Follow [FLEET-753](FLEET-753.md) for capture limits and canonical bytes.
Supply exactly one explicit UTC observation per digest and attest every
quoted OCC symbol under [FLEET-725](FLEET-725.md). Require
`VERIFIED_STANDARD_CONTRACTS`. Reject missing coverage, malformed inputs,
future quotes, duplicate slots and observations outside the weekday
15:00 or 19:45 UTC minutes. Use the precise observation for quote age,
including fractional seconds. Discard zero, crossed, prior-day or older
than 15-minute markets on either side. Wide markets stay in the sample.

## Measurement

- Treat each adjacent strike pair in original collector order as an
  independent opportunity. Require the same root, expiry and right,
  entry at 14–45 calendar DTE and strictly above the close DTE. The lower
  call or higher put is the near leg. Never bridge an unusable row.
- Match both original symbols in the same UTC slot exactly close DTE
  days before expiry. No alternate expiry, later quote, weekend roll,
  last-mark close or settlement. Count future slots as pending. Count
  missing or unusable due exits separately. With no matches return
  UNAVAILABLE and null metrics. INCOMPLETE metrics describe only matched
  pairs and cannot clear that direction.
- In dollars for 100 shares, let B = near bid minus wing ask and
  A = near ask minus wing bid, each times 100. Let M = (A + B) / 2 and
  W = 100 times strike distance. Require entry midpoint and directional
  natural premium strictly inside (0, W). Require exit midpoint and
  directional natural close in [0, W]. At each 1× and 2× tier reserve
  four fees plus entry A for debits or full W for credits. Never use a
  credit to finance collateral.
- Stress drag D = entry (A − B) + exit (A − B) + four tier fees.
  This charges the full bid-ask width on each of the four leg observations
  once against a midpoint reference. Debit gross loss L = entry M,
  credit L = W − entry M. Gross maximum profit = W − L. Report median
  100 × D / (W − L), averaging the central two for even counts.
  Binary breakeven = 100 × sum(L + D) / sum(W) under a common win
  probability. Retain thresholds over 100%. These are payoff bounds,
  independent of the observed mean change.
- Debit net change = exit M − entry M − D. Credit reverses the midpoint
  change and subtracts D. Each root remains LOCKED_BELOW_2500_USD
  unless the same direction has complete matched evidence, strictly
  positive mean net change and both percentages below 100 at both tiers.
  SHADOW_BENCH_ELIGIBLE permits only further offline study. Overlapping
  observations are correlated and do not form a funded portfolio.

All calculations and comparisons use exact money.Decimal values. The
CLI alone converts to base-10 WireDecimal strings with 2 places for the
cap, 16 for per-contract fees and 18 for percentages and mean change.
For example, the exact 100/3 below displays as 33.333333333333333333.
A verdict uses the unrounded values. Missing metrics stay null.

## Files and synthetic receipt

`internal/options/viability_eval.go` and `viability_eval_test.go` implement
the evaluator and exact boundary tests. `cmd/gelt-shadow-fleet/options.go`
adds a private input helper. `options_replay.go` changes only dispatch.
`options_viability.go` and `options_viability_test.go` isolate argument
parsing, publication and CLI refusal tests. This spec records the model.

The compiled Linux CLI used two invented QQQ 2025-02-21 calls at 100
and 100.50, observed February 7 and 14 at 19:45:09.123Z. Near markets
were 1.19/1.21 and 1.39/1.41. The wing stayed at 0.99/1.01. At seven
close DTE the $75 run gave the following one-pair results.

| Direction | Fee tier | Drag USD | Breakeven % | Median drag % | Net change USD |
| --- | --- | ---: | ---: | ---: | ---: |
| Debit | 1× | 10 | 60 | 100/3 | 10 |
| Debit | 2× | 12 | 64 | 40 | 8 |
| Credit | 1× | 10 | 80 | 50 | -30 |
| Credit | 2× | 12 | 84 | 60 | -32 |

The $50 cap excluded credit after fees. The $100 run admitted both.
QQQ cleared the synthetic debit stress. SPY and IBIT had no samples.
The default and explicit $75 receipts had identical SHA-256
`b8def1d52303fff701d77680086d407d62c37c7afbaa3d148a290bf9e8adc402`.
All six empty-environment CLI invocations, including overwrite and
mixed-operation refusals, produced zero network syscalls under strace.

Go 1.26.12 focused tests and race checks passed, as did repository vet,
build and golangci-lint 2.15.0 against the named base. TestArchitecture
reported 48/49 reachable, one pre-existing island, zero new islands,
no layer inversions and zero M1/M2/W findings. Repository-wide test
suites with network fixtures and the online vulnerability database
check were outside the offline run. Hosted CI remains separate.
