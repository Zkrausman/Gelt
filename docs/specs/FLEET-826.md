---
ticket: FLEET-826
issue: 660
preregistration_base: 99835baf26e75e2d01e1b89bf54cfeb302ed7879
scope: Batch 44 offline crypto sizing on fixed capped core
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 44 preregistration

Freeze these four rules before touching prices. Does changing exposure
while invested or checking relative strength before ETH entry improve
net return and maximum drawdown together against the matched control?
Batch 42 changed breakouts. Batch 23 changed the sleeve split or gated
ETH on BTC trend. Batch 6 proposed hourly spread reversion. Here both
sleeves keep their own cash and the original entry and exit signals.

| ID | RV sizing | ETH entry gate |
|---|---|---|
| `control_fixed_225` | off | off |
| `crypto_rv20_half_scale` | on | off |
| `crypto_eth_btc_ratio_gate` | off | on |
| `crypto_vol_and_ratio_joint` | on | on |

## Timing and sizing

At open i use closes through i−1 only. Keep the frozen BTC signed
variance gate (28), strict 55/20 breakout and exit, BTC tie priority,
entry-only daily VolCap below 4%, and no runner-up or same-open reversal.
For a fresh ETH winner require ETH[i−1] × BTC[i−21] strictly greater
than ETH[i−21] × BTC[i−1]. Equality vetoes. Keep a held coin under the
ordinary exit rules. A veto leaves a flat book flat.

Measure the selected coin's population variance of the last 20 daily
simple returns, using 21 completed closes. High means 365 times that
variance strictly exceeds 0.64. The low target is the ordinary $225
fee-inclusive budget. The high target is $150 gross exposure, the entry
floor specified by the ticket despite the rule name. Entry VolCap implies
annualized volatility below 80%, so a high reading can first affect a
continuing position. Keep VolCap fixed. Do not make high-volatility
entries eligible by changing the filter.

On crossing into high volatility, trim any excess over $150 at the open
if the sale meets $10. Never buy to reach the reduced target. On crossing
back, request restoration toward the $225 budget with the sleeve's own
cash, using the existing fee-funded buy and $150 gross minimum even for
adds. Count refused additions explicitly. Do not rebalance price drift,
retry within a regime, resize the ETF book or transfer cash. Record
actual trims, additions, subminimum refusals, high-volatility held days
and vetoed ETH entry decisions separately. Never count a partial trim as
a completed exit. All thresholds, fees, marks and deltas are exact.

## Matched accounts

Reset $500 per venue, cost and rule. Hold $50 in reserve, pay no interest
and exclude private inventory. Keep Batch 42's daily lowvol-capped-core
ETF plan, six funds, fixed $225 cap and $100 gross minimum. Veto QQQ, SMH
and XLE unless SPY exceeds its 200-close mean. Carry marks on closures.
Use 5 bp ETF and 25 bp crypto on both sides multiplied by 1, 2 and 3.
Opening or projected equity ≤ $425 or drawdown ≥ 15% from the running
peak including initial capital preempts trades. Latch liquidation at the
first tradable open, forbid reentry and liquidate on the final open.
Require the Batch 42 control's exact daily parity with the fixed replay.

Score 921 UTC opens from 2023-03-05 through 2025-09-10 separately for
Coinbase and Alpaca. Earlier ETF closes supply warmup only. Publish all
24 accounts, sides, completed crypto exits, breaker counts, ending equity,
fees, net percentage, maximum drawdown depth and matched differences.
Report 12-place WireDecimal strings and reduced integer pairs. Count
strictly higher net and strictly smaller drawdown jointly using exact
values. Ties do not pass. Descriptive only, no selection, tuning,
qualification, holdout reuse, orders, activation or spend.

## Inputs and reproduction

Follow [Batch 39 staging](FLEET-809.md#reproduction-and-verification).
Use only Batch 11 `inputs()` with the pinned `trainval-macro-etf-6-1d`,
`trainval-coinbase-1d-pre20250911` and `trainval-alpaca-1d-pre20250911`
directories. Authenticate all manifests and symbol references before bar
reads and payload digests before decoding. Never enumerate the parent,
read uncut roots or access sealed paths. Require the exact three calendar-
first exports with verified headers before prices, full hashes and exclusive
cutoff 1757548800. Only the preexisting pinned synthetic fixture is also
recognized, for testing the control parity refusal.

Use a private 0700 staging directory and single-link 0600 files as in
Batch 39. Run twice per format and compare bytes before publication.

```sh
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
args=(-crypto-sizing-screen -etf-tape "$work"/macro-*.json
  -coinbase-crypto-tape "$work"/coinbase-*.json
  -alpaca-crypto-tape "$work"/alpaca-*.json)
"$work/gelt-qualify" "${args[@]}" > "$work/batch44.json"
"$work/gelt-qualify" "${args[@]}" -markdown > "$work/batch44.md"
```

## Scope

- `internal/barbell500/crypto_sizing_screen.go` and its test implement the fixed comparison.
- `cmd/gelt-qualify/main.go`, `crypto_sizing_screen.go` and its test wire and validate the offline CLI.
- This spec, `docs/research/batch44-crypto-sizing.{json,md}` and `docs/research/HYPOTHESIS_LEDGER.md` carry the evidence.

## Evidence

Commit `e45b114cff1cbdaecef835c2c9cfc6dba4ff003e` froze the protocol.
Commit `b335834463bf6436ea34953540d78f8b1c544f3f` froze the implementation
and synthetic checks. All eight focused tests passed before staging.
The three manifest pins, ten symbol payloads, canonical exports and
calendar-first exports matched the Batch 11 and Batch 39 contracts.
The macro calendar had 1,288 sessions and each venue had 921.
The final timestamp was 1757462400 on every input.

Two successful invocations per format produced identical bytes.
An earlier JSON invocation exited 143 after producing output and is
excluded from the successful replay count.

| Artifact | SHA-256 |
|---|---|
| [JSON](../research/batch44-crypto-sizing.json) | `641fa0cfb1b1bfc682e26b7adeb9c9032cb8b165a215db004121d017df887c77` |
| [Markdown](../research/batch44-crypto-sizing.md) | `2a6ebd24e0e1cf46771892c36a38fcf39a1d70a21945a895bcb65f3bd7b49040` |

A separate Python Fraction replay of the four frozen rules on the same
staged inputs matched all 24 terminal accounts, trade and refusal counts,
fee totals, maximum drawdowns, exact pairs and 216 decimal displays.
The six controls matched the Batch 42 receipt for net return, drawdown
and both sleeves' costs. No breaker tripped.

### What changed at 2× costs

| Venue | Control net | RV net | Net change (pp) | Max DD in all arms | Crypto fees change |
|---|---:|---:|---:|---:|---:|
| Coinbase | 96.732926% | 97.089994% | +0.357068 | 7.574854% | +$0.008972 |
| Alpaca | 104.536592% | 103.168189% | −1.368403 | 7.574959% | −$0.034382 |

At every cost, Coinbase recorded six high-volatility continuation days
and Alpaca five. Each sizing account made one trim. One additional
Coinbase trim fell below the sale minimum. The buy minimum blocked both
Coinbase restorations and the one Alpaca restoration. No ETH entry was
vetoed, so the gate matched the control and the joint rule matched RV
sizing exactly. The sample cannot establish the effect of a binding veto.

Maximum drawdown tied the control in all 18 comparisons. None improved
both outcomes. Reject the alternatives for this screen and keep the
frozen reference unchanged. The venues share ETF inputs, and the three
fee tiers repeat the same opportunities.

### Drawdown accounting check

As in [Batch 42](FLEET-815.md), the running peak starts at $500 and
uses completed post-fee account marks. Both the opening value and
projected post-cost value are checked against the prior peak. A synthetic
$600 open with $0.125 in fees sets a $599.875 peak in both the original
book and the sizing replay. The next $509.95 open remains above the
inclusive breaker threshold of $509.89375. The parity test checks both
opens without changing any strategy code.
