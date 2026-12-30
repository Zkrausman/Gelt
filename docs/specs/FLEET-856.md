---
ticket: FLEET-856
issue: 721
scope: Tier 1 offline Batch 50 BTC washout sensitivity
batch_width: 6
control: btc_5
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 50 preregistration

This is the final daily price-filter check on this sample. The ledger,
intake registry and [Batch 36](../research/batch36-orthogonal-crypto-washout.md)
identify an existing rule. Test its local sensitivity only. Do not search
other parameters, change the lead, add an overlay or select a winner.

| Rule | Prior closes for strict low | Minimum loss over three intervals | Hold bars |
|---|---:|---:|---:|
| btc_5 (matched control) | 20 | 8% | 5 |
| drop_6_hold_5 | 20 | 6% | 5 |
| drop_10_hold_5 | 20 | 10% | 5 |
| drop_8_hold_4 | 20 | 8% | 4 |
| drop_8_hold_7 | 20 | 8% | 7 |
| low15_drop_8_hold_5 | 15 | 8% | 5 |
| low25_drop_8_hold_5 | 25 | 8% | 5 |

At open i, require at least 56 completed bars and the flat, ungated
BTC/ETH 55/20 signal from Batch 36. Buy BTC only if close i−1 is strictly
below all preceding window closes and is at or below the stated fraction
of close i−4 after the drop. Use next-open fills, $500 initial equity,
$275 idle, $225 maximum entry including fees and $150 minimum gross.
Charge 25, 50 or 75 bp per crypto side. Exit on trend resumption, the
hold limit, the final open or the first open after a latched post-cost
$425 or 15% peak drawdown breach. Never reenter on an exit open.
Require control parity with the frozen path at every mark and cost.

Use only [Batch 39's three pinned exports](FLEET-809.md#reproduction-and-verification)
from trainval-macro-etf-6-1d, trainval-coinbase-1d-pre20250911 and
trainval-alpaca-1d-pre20250911. Refuse paths containing holdout and
timestamps at or beyond 1757548800 UTC. Both crypto venues use the same
921 daily opens from 2023-03-05 through 2025-09-10. Earlier ETF sessions
supply warmup only. No 2022 BTC or ETH evidence is available.

## Measurements

Report all 42 cells. Compare net signs and signs of differences from the
matched control across venues at each fee, with ties matching only ties.
Measure signed Pearson and within-window midrank Spearman on daily account
returns when the Batch 36 capped-core lead ends below its running high.
Multiply its 5 bp ETF and 25 bp crypto costs by the same tier. No lead
sensitivity runs. Use the original strict 0.35 correlation test on both
full and drawdown windows. Report how many neighbors match the original
screen (both venues positive at 2×, both correlations below threshold on
both windows at all costs and no trips) and how many also stay positive
at 3×. Call a broad cost-resilient plateau only if all six do both.

Use the [local DSR method](FLEET-786.md#report-and-decision-rules)
with N=6 per venue and fee. Only the six new proposals contribute to
dispersion. Score the repeated control against the same hurdle. Replicas
and omissions add no trials. Include idle days. Undefined scores are
null. The normal approximation is descriptive only. Cumulative DSR is
unknown and the venues share market history.

For each completed control trade report its entry and exit dates, net
P&L and two exact leave-one-out account returns. First subtract just that
realized contribution with all other tickets fixed. Then keep cash during
that entire trade, including the exit open, and replay later decisions
with the changed cash, size and breaker state. Report every omission and
the worst remaining return. No replacement during the omitted interval.
Keep exact rational money through all accounting and threshold decisions.
Round only displays and approximate statistical quantities. No activation,
selection, trading, qualification or spend.

## Scope and files

- `internal/barbell500/washout_plateau.go` and `washout_plateau_test.go`
  implement and test the fixed grid, control parity, omissions and statistics.
- `cmd/gelt-qualify/main.go`, `batch50_cmd.go` and `batch50_cmd_test.go`
  isolate the offline flag, reject invalid invocations and render both formats.
- `docs/research/batch50-washout-plateau.json` and
  `docs/research/batch50-washout-plateau.md` contain the observations.
  `docs/research/HYPOTHESIS_LEDGER.md` records the decision and trial IDs.
- `docs/specs/FLEET-856.md` preserves the preregistration and evidence.

## Reproduction

The first 75 lines above were frozen before opening any price data.
`head -n 75 docs/specs/FLEET-856.md | sha256sum` gives
`340224bf6e7c23b751ad57e682a6842493603db298e5188c03a45ab7903f0de2`.
The replay and report templates were frozen as Git blobs
`7edb8255e3a3613cf8edecea71912aba1bc0076d` and
`5e9d22164d87994d5fbd52bc29ebb5718d3deb6d` respectively.
Include dispatch in the first commit. No parameters were fit.

Use [Batch 39 staging](FLEET-809.md#reproduction-and-verification)
with umask 077 and a private `work` directory. Batch 11's `inputs()`
checks all three manifests before reading prices. Verify all three
canonical export hashes and the calendar-first hashes below. The CLI
requires single-link private files in the same directory and validates
all calendar prefixes before reading prices. It checks each full digest
before decoding. The only other pin set identifies synthetic fixtures.
The 1,288 ETF sessions span 2020-07-27 through 2025-09-10 UTC. Neither
venue has crypto observations before 2023-03-05 in these exports.

From the repository root run each Go command and replay under the shared
`/tmp/zack-gelt-heavy-tests.lock` with `GOMAXPROCS=2`,
`GOFLAGS=-buildvcs=false`, `GOPROXY=off` and a disk-backed GOTMPDIR.

```sh
go build -p 2 -o "$work/qualify" ./cmd/gelt-qualify
set -- -batch50-washout \
  -etf-tape "$work/macro-c2a4cba65ab0550b518ba29826e198e04419bd91fa3ef62da296d7cd28ceb889.json" \
  -coinbase-crypto-tape "$work/coinbase-4bf955cc65c3ad0cd3c8f3d3f793f33055357cf914f803e8d0eac7d2420954e1.json" \
  -alpaca-crypto-tape "$work/alpaca-903f12c98274ac1027fcbd6c9f302bf6fff476e11753ef80577f881718dd61ed.json"
"$work/qualify" "$@" > "$work/report.json"
"$work/qualify" "$@" -markdown > "$work/report.md"
cmp "$work/report.json" docs/research/batch50-washout-plateau.json
cmp "$work/report.md" docs/research/batch50-washout-plateau.md
```

[JSON](../research/batch50-washout-plateau.json) preserves exact amounts
as numbers or rational strings. The [tables](../research/batch50-washout-plateau.md)
round money and percentages to six places. Correlations truncate to nine
places after exact comparison. For local DSR use the larger of the sample
deviation of the six daily Sharpes and 1/√920, multiplied by the N=6
expected maximum factor 1.300140787845584. Use sample return deviation,
population skew and non-excess kurtosis. Scaled integer moments and
40-place roots precede a normal CDF approximation displayed to nine
places. The higher trial count and different dispersion make this a
different hurdle from Batch 36. Neither score measures cumulative DSR.

## Findings

Reject the six-of-six plateau. The return survived several changes to
the decline threshold and lookback. The four-bar exit lost money on both
venues at 2× and 3×. The seven-bar exit stayed positive but reduced 2×
net by 3.81 to 3.87 percentage points. The 15-close rule tied the control
on every reported metric. These overlapping trials offer limited evidence
of stability. Net and delta signs agreed in all 18 paired comparisons.
There were zero trips and all full and drawdown correlations cleared the
signed 0.35 test.

| Venue | Cost | Control net % | Worst single omission % | Four-bar net % | Control local DSR |
|---|---:|---:|---:|---:|---:|
| Coinbase | 2× | 8.316265 | 4.397377 | −0.052507 | 0.297080480 |
| Alpaca | 2× | 8.316847 | 4.440168 | −0.161539 | 0.295567444 |
| Coinbase | 3× | 6.221107 | 2.546212 | −2.030387 | 0.237691007 |
| Alpaca | 3× | 6.220767 | 2.587870 | −2.134620 | 0.236735156 |

Omitting April 9–14, 2025 cost the most on both venues at every fee.
All 54 single omissions stayed positive under both definitions. At 3×
that one trade still contributed over half the net gain. Nine trades on
shared dates cannot establish resilience to two missed rebounds or to a
2022 crypto bear market. End daily price-filter screens on this sample.

## Verification

Synthetic cases cover strict lows, equality at each drop limit, next-open
execution, all fee tiers, minimum gross, trend and terminal exits, latched
risk, omitted windows, resizing, null scores, control drift, locks and
cutoff failures. The two research test modules passed 30 tests. The
intake parser recognized all seven identifiers. A separate Fraction
replay reproduced net, drawdown, fees, trades and breaker counts for
all 42 cells and both omission measures for all 54 cases. A separate
normal CDF check matched all local scores at displayed precision.
The six control cells matched Batch 36 on exact account metrics and
both correlation windows.

- JSON SHA-256 `3ea4ddcf02692cf0e070527eb3e80fbf3ae6811afa37ff221147e63913cdc5c7`
- Markdown SHA-256 `339c971cac845125ce5afb28909ae65713f68e75c8dfeeca1a1b58f46b386928`

Before CLI integration, the pinned exports were run directly through
the replay and renderer. The engine and architecture race suites,
repository build, vet and new-findings lint passed on that work.
Require byte-for-byte CLI reproduction after wiring. Record the
integrated source, final checks and independent review in the PR.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.
