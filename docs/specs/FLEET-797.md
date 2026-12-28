---
ticket: FLEET-797
issue: https://github.com/Zkrausman/Gelt/issues/604
base: 8c1f7adbf1be28379fd5f3b9f9a84dd624b999c3
scope: Tier 1 offline Batch 37 crisis-convexity screen
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
batch_width: 6
---

# Batch 37 preregistration

Reserve six static, unlevered defensive allocations before reading prices.
The four single-fund controls are GLD (gold), SHY (short Treasuries),
IEF (intermediate Treasuries) and UUP (dollar exposure). The two equal
initial splits are GLD/SHY for lower duration and GLD/UUP for dollar
strength during stress. They drift without rebalancing. A four-way split
would violate the $100 ETF floor. No optimization, timing signal, ranking,
selection or changes to the frozen lead.

Batches 11, 12 and 14 used conditional defensive rotation including GLD
and TLT. Batch 25 timed bonds with an equity cross. The intake HISTORY
and historical() registry also cover ETF momentum. These six exposures
test unconditional protection from the first open, without a trigger,
return lookback or new parameters. They make no claim of option convexity.

Each independent $500 account allocates $225 including fees and keeps
$275 idle. Buy once at the first available open. Charge 5 bp per ETF side
at 1× and 10 bp at 2×. Mark after costs and latch at equity ≤ $425 or
drawdown ≥ 15% from the running peak including initial capital. Sell on
the next available open after a breach or the last open, whichever comes
first. Reject an unsettled sale below $10. No reentry.

Reset for both windows. Use 251 ETF opens in calendar 2022 versus the
standalone Batch 35 ETF control. Use 921 UTC days from 2023-03-05 through
2025-09-10, carrying marks between the 632 ETF opens, against both venue
versions of capped core. Earlier macro sessions only initialize the
unchanged LowVol/SPY200 reference. Use signed variance (28), VolCap
55/20 and InvVol (20) with the $225 ETF ceiling and 25 bp per crypto
side times the cost multiplier. No crypto history is inferred for 2022.

On days when the lead ends below its running peak, measure signed Pearson
on the two drawdown depths and both Pearson and tied-midrank Spearman
on aligned simple net returns as in Batch 36. Require each strictly below
0.35 before display on every window, venue and tier. Undefined fails.
For descriptive retention also require positive 2× net in both windows
and zero candidate trips throughout. Report deflated Sharpe separately
at N=6 within each window and tier. Venue repeats are not new trials.
Cumulative trials, DSR and eligibility are unknown. No promotion.

## Scope and command

Commit `766a8663374bd4ea94526cb7c0ac0d634f284b57` registered the above
rules, CLI and tests before price access. Reading the pinned payloads
identified the venue and volume fields. The reader and fixtures now
validate those fields. No candidate, window or threshold changed.

- `internal/barbell500/crisis_convexity.go` and `crisis_convexity_test.go`
  implement and exercise the reader, accounts, controls and statistics.
- `cmd/gelt-qualify/main.go`, `crisis_convexity.go` and its `_test.go`
  dispatch the offline screen and exercise the executable entry point.
- This specification, the [report](../research/batch37-crisis-convexity.md),
  [stdout](../research/batch37-crisis-convexity.json) and
  [ledger](../research/HYPOTHESIS_LEDGER.md) record the protocol and findings.

Use the four literal Train+Val directories below under
`~/.local/share/gelt-datalake/`. Never enumerate the parent. Match the
crisis manifest before opening any payload. For the three frozen
exports use [Batch 11 inputs()](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
as in [FLEET-776](FLEET-776.md#reproduction). The manifest digests
below refer to the nested objects, before the outer envelope.

| Directory | Manifest SHA-256 |
|---|---|
| trainval-crisis-etf-4-1d | `14f7339472042f948d27b3d022d2b21a6f30fc00514e28460ab3faee30c7ba9a` |
| trainval-macro-etf-6-1d | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` |
| trainval-coinbase-1d-pre20250911 | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` |
| trainval-alpaca-1d-pre20250911 | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` |

From the checkout root under the shared heavy-test lock, set
`umask 077` and create `work` with `mktemp -d /tmp/gelt-trainval-XXXXXXXX`.
Stage the three authenticated exports there. Match their byte digests
against `macroDigest`, `coinbaseDigest` and `alpacaDigest` in
`internal/barbell500/voltarget_2022.go`. Keep all raw inputs outside Git.

```sh
export GOFLAGS=-buildvcs=false GOMAXPROCS=2 GOTOOLCHAIN=go1.26.12
export GOTMPDIR="$HOME/.cache/gotmp" GOWORK=off GOPROXY=off
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -crisis-convexity-screen \
  -crisis-etf-tape "$HOME/.local/share/gelt-datalake/trainval-crisis-etf-4-1d" \
  -etf-tape "$work/macro.json" -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/receipt.json"
cmp "$work/receipt.json" docs/research/batch37-crisis-convexity.json
```

The screen flag comes first. Each path flag must occur exactly once
with a separate argument. No other options. Completed screens exit 0
even on rejection. Invalid arguments, inputs or replay exit 2 without
a report. Output errors also exit 2.

## Input contracts

Require owned 0700 directories and owned 0600 single-link regular files.
All session timestamps are increasing UTC midnight integer seconds
strictly below 1757548800. The exact production digests bind all fields,
including metadata, calendars and payload names.

- Crisis `manifest.json` is a compact JSON object with `manifest` and
  `sha256`. Its byte SHA-256 is
  `ff5e112247703558dab4394643e182f6ebdda6b1f374927d62021fc753aa69ad`.
  The nested `gelt.crisis-etf-train-val.v1` schema fixes `venue`,
  `timeframe`, `provenance`, `symbols` (GLD, SHY, IEF, UUP in that order),
  `start`, `start_utc`, `validation`, `validation_utc`, `end`,
  `end_exclusive_utc` (2025-09-11T00:00:00Z), `holdout_end` metadata,
  `holdout_materialized` (false), `calendar_sha256`, `sessions`,
  `total_common_sessions`, `trainval_sessions` and `trainval`.
  Both counts are 1284, including 251 sessions in 2022.
- `trainval` maps each symbol to a lowercase SHA-256. Read only the
  corresponding `<digest>.json` files. Require compact key-sorted
  objects with `symbol`, `venue` (`alpaca-etf`) and aligned `bars`.
  Each bar has integer `ts` and unsigned decimal strings `o,h,l,c,v`,
  up to 18 integer and 18 fractional digits. OHLC must be positive
  with open and close within the low/high range.
- The three frozen files use `research.factory.ledger.encode` over
  `{tier3_locked, route, source, sessions, bars}` with true,
  `ROUTE_SHADOW_ONLY`, file stem, timestamp array and a map from symbol
  to aligned pairs of original open and close strings. Macro has 1288
  sessions for GLD, QQQ, SMH, SPY, TLT, XLE. Each crypto venue has 921
  daily BTC/USD and ETH/USD observations.
- Tests use only `$work/crisis` and three synthetic tapes. This
  unwrapped `gelt.crisis-etf-synthetic.v1` header has `schema`,
  `holdout_materialized` (false), `end`, `end_exclusive_utc`, `sessions`
  (weekdays from 2021-01-04 through 2025-09-10), `symbols` and
  `trainval`. Mixed synthetic and observed sources fail.

## Output contract

One JSON object plus LF. The top-level `schema` is
`gelt.batch37.crisis-convexity.v1`, `status` is `NOT_QUALIFIED`,
`route` is `ROUTE_SHADOW_ONLY`, `tier3_locked` is true,
`holdout_materialized` is false, `synthetic` is boolean, `split` is
`trainval`, `lead` names the frozen reference, `batch_width` is 6 and
`cumulative_trials` and `cumulative_dsr` are null. `tape_sha256` maps
`crisis_manifest` (outer envelope), `macro`, `coinbase` and `alpaca`
to byte digests. Candidate keys are `gold`, `short_treasury`,
`intermediate_treasury`, `dollar`, `gold_short` and `gold_dollar`.
Top-level `pass_corr_lt_035` and `dispositions` map these to the
all-comparisons boolean and descriptive `active` or `rejected` status.

- `windows` contains `bear_2022` then `trainval` for each stress 1 and 2.
  Each has `window`, integer `stress`, `observations` and `etf_sessions`,
  plus `leads` keyed by `etf_only` or by `coinbase` and `alpaca`,
  and `candidates` keyed by rule.
- Accounts report `final_equity` and `fees_usd` in dollars, `net_return`
  and `max_dd` in fractions, integer `sides` and latched `breaker_trips`
  (0 or 1). Financial fields use 18-place base-10 `WireDecimal` display
  strings. Each account also has an `exact` object keyed by those
  four fields. Its values are [numerator, denominator] pairs of
  reduced integer strings with positive denominator. Use these pairs
  for exact reconstruction without passing ratios to JavaScript Number.
  Candidates add `funds`, `batch_local_dsr`, `pass_corr_lt_035` across
  leads and `lead_drawdown` keyed like `leads`.
- Each comparison has `depth_pearson`, `returns` (integer `days`,
  `pearson`, `spearman`, combined boolean `below_035`) and boolean
  `pass_corr_lt_035`. Compute depth as one minus equity divided by
  running peak. Simple returns start from $500. For exact scaled
  covariance C and variance product V require V > 0 and either C < 0
  or 400 C² < 49 V. Correlation strings truncate toward zero at nine
  decimals. Undefined statistics are null.
- Compute daily sample Sharpe and population skew and kurtosis from
  exact sums through fourth order. The local DSR uses the larger of
  cross-rule Sharpe sample deviation and 1/√(days−1) with the six-trial
  [orthogonal gate](../../research/portfolio/orthogonal_gate.py) hurdle.
  Only this descriptive approximation converts dimensionless ratios
  to floating point for roots and normal probabilities. Report nine
  decimal places. No DSR enters a decision.

## Evidence

The 27,580-byte [stdout receipt](../research/batch37-crisis-convexity.json)
including its final LF has SHA-256
`a078ba325fcbbd150f1e90b396a876a2a5362f877d221ccabbd795f2bef82321`.
The compiled screen emitted no network syscalls under `strace -f -e trace=network`.
Independent Fraction replay reconciled all 24 candidate accounts and both
ETF-only controls, including 2022 correlations. All six lead summaries
matched Batch 35 and the four combined summaries matched Batch 36.
The existing Python DSR diagnostic on a 24-place comparison projection
agreed at nine places for all 24 rows. Only GLD/UUP met the descriptive
screen. Holdout remained sealed. No routes, trial ledger or frozen
parameters changed.

The wire-format regression reproduced JavaScript NaN on the recurring
GLD/UUP net return. After the display correction all 120 amounts parse
as finite numbers and all 120 exact pairs recover the original values.
Every other output field remained identical.
