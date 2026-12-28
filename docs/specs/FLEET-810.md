---
ticket: FLEET-810
issue: 632
base: ccead4840fd1b136949871436763d961846f2607
scope: Tier 1 offline SHY carry screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 40 preregistration

Does SHY improve net return over 0% cash when capped core leaves the
ETF book empty? Freeze four rules before accessing prices.

| Rule | Consecutive empty ETF decisions needed to park |
|---|---:|
| `idle_cash_0pct` | Never |
| `shy_on_veto_immediate` | 1 |
| `shy_on_veto_confirm_3d` | 3 |
| `shy_on_veto_confirm_5d` | 5 |

Rank the original six-fund universe with frozen LowVol 120/20. SPY is
the benchmark. A QQQ, SMH or XLE winner requires SPY strictly above its
200-session mean. Count a veto or no positive winner using only completed
closes. At the next ETF open, park on reaching the count. A valid core
signal resets the count and replaces SHY at that open. Market closures
carry the mark without counting. A failed core fill is not a veto.

Use the adjusted SHY opens as total return. No separate distribution
or interest credit. Start each $500 account with two $225 books and $50
reserved. Keep the independent core-only sizing control, 20-day InvVol,
high-water resizing, $225 ETF budget ceiling and idle surplus rules.
Positions can appreciate. Pay 5 bp on each ETF side including SHY and
25 bp on each crypto side times the tier. Require gross entries of $100
and $150 respectively after funding fees. Count a round trip on full
exit. Attribute resizes at the same per-side rate. Fail on sales below $10.

Latch at equity ≤ $425 or drawdown ≥ 15% including the initial peak.
In all three carry arms, a gap through the limit preempts any hold or
switch and liquidates at that open, including when a core ETF is held.
Preview the post-cost book before parking or continuing SHY.
If it would breach, latch and flatten instead. Closed books exit on
reopening. Keep the idle control's frozen post-cost latch. Liquidate
at the last open. No restart within a window.

Reset for the 251 ETF opens in 2022 with crypto idle, then for each
venue's 921 UTC opens from 2023-03-05 through 2025-09-10. Retain the
BTC signed variance gate (28) and VolCap 55/20. Use 1×, 2× and 3×.
Earlier closes only warm up the indicators. Reject every timestamp
at or beyond 1757548800. No access to the permanently retired window.

Follow Batch 38 for net, peak drawdown, equity-weighted cash including
reserve and Calmar (compound annual return divided by drawdown, null
at zero drawdown). Use one year or 921/365 years, with the fractional
root isolated to 30 places. Subtract paired values before display.
No selection, tuning, qualification, deployment or spending.

## Files

- `internal/barbell500/shy_carry.go` and `shy_carry_test.go` implement
  the fixed replay and check parity, timing, floor, fees and breakers.
- `cmd/gelt-qualify/main.go`, `shy_carry.go` and `shy_carry_test.go`
  wire the screen and exercise synthetic acceptance and refusals.
- This spec, `docs/research/batch40-shy-carry.{md,json}` and
  `docs/research/HYPOTHESIS_LEDGER.md` record the protocol and results.

## Inputs and reproduction

Commit `9fa1cbe48f5ce0f1e34850acee272c25eb361043` wired the screen and
registered the four rules before price access. Use only these literal
children of `~/.local/share/gelt-datalake/`. Never enumerate the parent.
All four last timestamps were 1757462400. The crisis provenance specifies
`adjustment=all`. Its SHY payload SHA-256 is
`d29a4dde380ebb77dd89c4b9c755b742ff18eda99b4af0497c5a46c1511ea9b2`.

| Directory | Nested manifest SHA-256 | Staged bytes or crisis envelope SHA-256 |
|---|---|---|
| trainval-macro-etf-6-1d | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` | `f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d` |
| trainval-coinbase-1d-pre20250911 | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` | `02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d` |
| trainval-alpaca-1d-pre20250911 | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` | `f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684` |
| trainval-crisis-etf-4-1d | `14f7339472042f948d27b3d022d2b21a6f30fc00514e28460ab3faee30c7ba9a` | `ff5e112247703558dab4394643e182f6ebdda6b1f374927d62021fc753aa69ad` |

With umask 077, create `work` via `mktemp -d /tmp/gelt-trainval-XXXXXXXX`.
Authenticate the four headers above before prices. Use the [Batch 11
loader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
`inputs()` and `research.factory.ledger.encode` per the [Batch 37 input
contracts](FLEET-797.md#input-contracts). Match the three staged digests.
Keep raw data private and outside Git. From the checkout root run under
`flock /tmp/zack-gelt-heavy-tests.lock`.

```sh
export GOMAXPROCS=2 GOFLAGS=-buildvcs=false GOTOOLCHAIN=go1.26.12
export GOTMPDIR="$HOME/.cache/gotmp" GOWORK=off GOPROXY=off
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -shy-carry-screen \
  -crisis-etf-tape "$HOME/.local/share/gelt-datalake/trainval-crisis-etf-4-1d" \
  -etf-tape "$work/macro.json" -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/screen.json"
cmp "$work/screen.json" docs/research/batch40-shy-carry.json
```

## Evidence

The [complete results](../research/batch40-shy-carry.md#matched-accounts)
and [102,786-byte receipt](../research/batch40-shy-carry.json) cover all
36 accounts. SHA-256 including LF is
`673ea77192619e144e71edac670b11c6b2fee34cb964277e8753484e395a07f8`.
All nine cash controls matched Batch 38 `lead_100` exactly on final
equity, net, drawdown, fees and idle cash (0.000000 drift), Calmar
display and trips. A separate Python Fraction calculation reproduced
all 12 bear accounts and all 36 SHY trip counts. All 36 net identities
and deltas reconciled, with 90-digit Decimal checks of annualization.

At 2×, immediate parking lost 1.783400 points in 2022 and gained
0.087378 points on both Train+Val venues. The one common veto episode
limits the evidence. No selection. A–D follow registration order above.
Deltas are paired percentage points. RT counts full SHY exits.

| Window or venue | Cost | Rule | Net % | Δ net | DD % | Δ DD | Calmar | RT | SHY fees $ | Idle % | Trips |
|---|---:|:---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | A | 7.401397 | 0.000000 | 3.281633 | 0.000000 | 2.255401 | 0 | 0.000000 | 91.835253 | 0 |
| 2022 | 1× | B | 5.976393 | -1.425004 | 3.705767 | 0.424135 | 1.612727 | 8 | 1.796436 | 58.587539 | 0 |
| 2022 | 1× | C | 6.162324 | -1.239072 | 3.742572 | 0.460939 | 1.646548 | 6 | 1.346901 | 61.133497 | 0 |
| 2022 | 1× | D | 6.307705 | -1.093691 | 3.732260 | 0.450627 | 1.690050 | 5 | 1.122265 | 62.951397 | 0 |
| 2022 | 2× | A | 6.989201 | 0.000000 | 3.369248 | 0.000000 | 2.074410 | 0 | 0.000000 | 91.818659 | 0 |
| 2022 | 2× | B | 5.205801 | -1.783400 | 3.906283 | 0.537035 | 1.332674 | 8 | 3.591078 | 58.425954 | 0 |
| 2022 | 2× | C | 5.481502 | -1.507699 | 3.959253 | 0.590005 | 1.384479 | 6 | 2.692457 | 61.012036 | 0 |
| 2022 | 2× | D | 5.671715 | -1.317486 | 3.947019 | 0.577772 | 1.436962 | 5 | 2.243408 | 62.850311 | 0 |
| 2022 | 3× | A | 6.577417 | 0.000000 | 3.457292 | 0.000000 | 1.902477 | 0 | 0.000000 | 91.801998 | 0 |
| 2022 | 3× | B | 4.435979 | -2.141438 | 4.108702 | 0.651411 | 1.079655 | 8 | 5.383927 | 58.263103 | 0 |
| 2022 | 3× | C | 4.801360 | -1.776058 | 4.177537 | 0.720245 | 1.149328 | 6 | 4.036669 | 60.889813 | 0 |
| 2022 | 3× | D | 5.036360 | -1.541057 | 4.163189 | 0.705897 | 1.209736 | 5 | 3.363432 | 62.748671 | 0 |
| Coinbase | 1× | A | 99.453572 | 0.000000 | 5.192659 | 0.000000 | 6.060663 | 0 | 0.000000 | 63.960533 | 0 |
| Coinbase | 1× | B | 99.582421 | 0.128849 | 5.192659 | 0.000000 | 6.067144 | 1 | 0.222092 | 63.755154 | 0 |
| Coinbase | 1× | C | 99.531219 | 0.077646 | 5.192659 | 0.000000 | 6.064569 | 1 | 0.222014 | 63.879064 | 0 |
| Coinbase | 1× | D | 99.524791 | 0.071219 | 5.192659 | 0.000000 | 6.064245 | 1 | 0.221998 | 63.943224 | 0 |
| Coinbase | 2× | A | 94.769372 | 0.000000 | 5.329511 | 0.000000 | 5.673789 | 0 | 0.000000 | 63.472053 | 0 |
| Coinbase | 2× | B | 94.856751 | 0.087378 | 5.329511 | 0.000000 | 5.678133 | 1 | 0.443818 | 63.255930 | 0 |
| Coinbase | 2× | C | 94.824659 | 0.055287 | 5.329511 | 0.000000 | 5.676538 | 1 | 0.443663 | 63.382698 | 0 |
| Coinbase | 2× | D | 94.818247 | 0.048874 | 5.329511 | 0.000000 | 5.676219 | 1 | 0.443632 | 63.447776 | 0 |
| Coinbase | 3× | A | 89.253203 | 0.000000 | 5.582465 | 0.000000 | 5.152568 | 0 | 0.000000 | 62.804004 | 0 |
| Coinbase | 3× | B | 89.294541 | 0.041337 | 5.581221 | -0.001244 | 5.155713 | 1 | 0.665232 | 62.575602 | 0 |
| Coinbase | 3× | C | 89.262521 | 0.009318 | 5.582184 | -0.000280 | 5.153277 | 1 | 0.665000 | 62.704581 | 0 |
| Coinbase | 3× | D | 89.256123 | 0.002919 | 5.582377 | -0.000088 | 5.152790 | 1 | 0.664953 | 62.770827 | 0 |
| Alpaca | 1× | A | 101.201081 | 0.000000 | 5.204284 | 0.000000 | 6.134610 | 0 | 0.000000 | 64.792787 | 0 |
| Alpaca | 1× | B | 101.334672 | 0.133591 | 5.204284 | 0.000000 | 6.141279 | 1 | 0.222092 | 64.588194 | 0 |
| Alpaca | 1× | C | 101.302506 | 0.101425 | 5.204284 | 0.000000 | 6.139673 | 1 | 0.222014 | 64.712689 | 0 |
| Alpaca | 1× | D | 101.296078 | 0.094997 | 5.204284 | 0.000000 | 6.139352 | 1 | 0.221998 | 64.776535 | 0 |
| Alpaca | 2× | A | 96.535392 | 0.000000 | 5.384500 | 0.000000 | 5.702526 | 0 | 0.000000 | 64.316405 | 0 |
| Alpaca | 2× | B | 96.622771 | 0.087378 | 5.382040 | -0.002460 | 5.709410 | 1 | 0.443818 | 64.101065 | 0 |
| Alpaca | 2× | C | 96.590679 | 0.055287 | 5.382943 | -0.001556 | 5.706882 | 1 | 0.443663 | 64.227293 | 0 |
| Alpaca | 2× | D | 96.584266 | 0.048874 | 5.383124 | -0.001376 | 5.706376 | 1 | 0.443632 | 64.292051 | 0 |
| Alpaca | 3× | A | 92.089719 | 0.000000 | 5.694804 | 0.000000 | 5.184627 | 0 | 0.000000 | 63.787692 | 0 |
| Alpaca | 3× | B | 92.131056 | 0.041337 | 5.693547 | -0.001257 | 5.187711 | 1 | 0.665232 | 63.560920 | 0 |
| Alpaca | 3× | C | 92.099037 | 0.009318 | 5.694520 | -0.000283 | 5.185322 | 1 | 0.665000 | 63.689023 | 0 |
| Alpaca | 3× | D | 92.092638 | 0.002919 | 5.694715 | -0.000089 | 5.184845 | 1 | 0.664953 | 63.754767 | 0 |

## Local verification

All eight `TestShy` cases passed in `./internal/barbell500` and
`./cmd/gelt-qualify`. The parity test compares every post-cost mark,
drawdown and fees at each tier with the frozen paths. Synthetic cases
exercise the SPY tie, market closures, switches, the exact $100 floor,
both sides of the fee ledger, $425 equality, projected fees, no reentry
and refusal of a correctly hashed SHY payload at and beyond the cutoff.
The 24 Batch 11 and Batch 23 Python unit tests passed. These checks
and the historical screen grant no execution or qualification authority.

The review regression on `2a5f1c0f944e83da76a202ab89c1dbcbaa053915`
reproduced a GLD hold after a 40% opening gap left about $409.93 of
equity. The carry arms now liquidate at that open. The idle control
retains frozen timing. No observed account crossed either limit.
