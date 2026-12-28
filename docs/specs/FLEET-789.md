---
ticket: FLEET-789
issue: https://github.com/Zkrausman/Gelt/issues/585
title: Batch 36 crypto washout rebound
base: 828fe57daef97bbb9a66a90758d90928b0c3f8e9
scope: Tier 1 offline Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
batch_width: 4
---

## Preregistration

Freeze the 120d, LowVol, VolCap and SignedVar family after Batch 35.
No new neighbors. Use its capped core only as a fixed reference.
Reserve exactly BTC/USD × {3, 5} and ETH/USD × {3, 5}. Each is an
independent long-only account. There is no ranking across the four.

Before open i, update one independent, ungated 55/20 BTC/ETH Donchian
signal using only completed closes, including persistent holds. Require
its full 56-close history and an empty signal. Enter the named coin
only when its last close is strictly below all preceding 20 closes and
at least 8% below the close three intervals earlier. The fixed threshold
identifies a sharp multiday selloff reaching a fresh low. Batch 12 instead
ranked declines from intraday highs above SMA200 and used a mean exit.
Exit at open i+3 or i+5, earlier on trend resumption, after a breaker or
at the last open. No same-open reentry or pyramiding.

Start $500 with $275 idle. Buy up to $225 including fees, limited by
sleeve cash, minimum $150 gross. Sell at least $10 gross or refuse
unsettled evidence. Use 25 bp per crypto side and 5 bp per ETF side,
multiplied by 1, 2 and 3. Latch on post-cost equity ≤ $425 or drawdown
≥ 15%, exit next open and never restart. Score only 921 UTC daily opens
from 2023-03-05 through 2025-09-10 inclusive, including cash days and
the initial zero return. Prior ETF closes initialize signals only.

Compare each series to the same venue and cost tier of the frozen
`macro6_lowvol_spy200_cap225`, `signedvar_volcap_55_20`, `invvol`
path with enforced breakers. Measure signed Pearson and tied-midrank
Spearman on exact simple net returns, both full window and on dates
when the lead ends strictly below its running peak. Include declines
and underwater rebounds, exclude recoveries. Require all four strictly
below 0.35 on both venues at all tiers. Undefined correlations fail.
Require positive net on both venues at 2× and zero trips throughout.
An active result is descriptive only. Otherwise record rejection.

Four is the batch width only. Report a separate batch-local DSR
approximation per venue and cost using #587's submitted Sharpe dispersion
and sampling-error floor. No historical dispersion or cumulative count
is attested, so leave cumulative DSR and eligibility unevaluated.
Do not reset or modify a trial ledger. No selection or qualification.

## Files and reproduction

- `internal/barbell500/crypto_washout_rebound.go` and its
  `_test.go` implement and test the independent accounts, frozen
  reference, underwater mask and exact signed correlation comparisons.
- `cmd/gelt-qualify/main.go`, `washout.go` and `washout_test.go`
  expose and test the offline command. A completed screen exits 0 even
  on rejection. Invalid inputs exit 2 without a partial result.
- This spec, `docs/research/batch36-orthogonal-crypto-washout.md`,
  its JSON record and `docs/research/HYPOTHESIS_LEDGER.md` carry the
  protocol, evidence and research dispositions.

Commit `e2a7b0ae5969959e2266f14dbc71f45783ad1d05` registered the rules,
CLI and tests before observing prices. No standard barbell manifest or
parameter registry changed. Use the three isolated exports described in
[FLEET-776](FLEET-776.md#reproduction). Validate all three manifest pins,
payload hashes, provenance, sessions and cutoff with Batch 11 checks.
Only open those literal directories. Do not list the parent catalog.
Use the original open and close strings in the canonical
`research.factory.ledger.encode` format. Require a 0700 directory
created by `mktemp -d /tmp/gelt-trainval-XXXXXXXX` and owned 0600
single-link files. Run from the checkout root under the heavy-test lock.

```sh
export GOFLAGS=-buildvcs=false GOMAXPROCS=2 GOTOOLCHAIN=go1.26.12
export GOTMPDIR="$HOME/.cache/gotmp" GOWORK=off
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -crypto-washout-screen -etf-tape "$work/macro.json" \
  -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/report.json"
sha256sum "$work/report.json"
```

Each return is a JSON decimal or a recurring rational string. Decode
numbers directly into exact fractions. The first element is the first
UTC date, followed by one observation per day. For each window, use
integer moments after independent denominator scaling. With covariance
numerator C and variance product V, require V positive and either C
negative or 400 C² < 49 V. Display correlations truncated toward zero
at nine places. Double tied midranks are recomputed within each window.

For the separate local diagnostic, group the four candidate arrays by
venue and tier. Convert each exact return x to `round(x * 10**24)`
using rational ties-to-even. Apply `_moments`, `_hurdle(moments, 921, 4)`
and `_dsr` from `research/portfolio/orthogonal_gate.py` to these arrays.
Only this existing statistical approximation uses the scaled projection.
The screen uses the exact series. A future cumulative calculation needs
a caller-attested count of all reserved attempts, including this batch.

## Verification and disposition

The original registration above is patch-equivalent to branch commit
`0318fc02cbdfaea640a1ff3357b9c49e542ff55b` after integration. The
[research report](../research/batch36-orthogonal-crypto-washout.md)
and [JSON record](../research/batch36-orthogonal-crypto-washout.json)
give all six matched comparisons and source pins. The 656 earlier ETF
sessions initialized indicators only. No trades, marks, scored returns
or correlation observations precede 2023-03-05. The original 120/200/28
center uses the same winner, veto, gate and execution path as Batch 35.
No separate 2022 run or parameter sweep was performed.

The compiled entry point produced SHA-256
`3fd7fa1dc6206d4a846f4ec1535bbfae7d567ca34986655af4b5d63175dd3940`
on the three approved exports. Before recording results, compare each
venue and fee tier to the corresponding Batch 35 `factors[3]` entry.
Require identical tape hashes, terminal equity, net, maximum drawdown,
total fees, sides and trips. Check each calendar against the 921 daily
UTC opens and compound each lead return series from $500. All matched.
An independent Fraction replay matched all 24 candidate return series
and account totals. Recomputing both correlation measures at 75-digit
precision matched all 96 displayed values and gate decisions.

Five-day BTC alone passed the descriptive screen. Reject the other three
on negative 2× net. Both ETH rules also halted in at least one scenario.
Nine five-day BTC trades per venue and low batch-local DSR estimates
provide limited evidence. No selection, qualification or activation.

Synthetic controls cover strict thresholds, ties, unobservable variance,
missing dates, cutoff refusal, stops, fees, breakers, ticket floors,
terminal settlement and exact daily frozen-path parity. Repeated compiled
synthetic runs produced identical output. The invalid cutoff exited 2
with no stdout. Full normal and race suites passed on the ticket branch
before the disjoint portfolio integration. On green master `16b95f9`,
the rebuilt binary matched SHA-256
`287db44246d7a5e9894f5bd72bd57b5ddd68baa17fcb1dcfae9dc0745c9797b5`.
Focused normal and race tests, architecture, vet, lint, intake, plateau
and portfolio tests passed. Reachability stayed at 49/50, with no new
islands, layer inversions or floating-point findings.
