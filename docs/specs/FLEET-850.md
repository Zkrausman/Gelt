---
ticket: FLEET-850
issue: 710
base: d58dff9250b4263514c7fdcc3f0bf6a1814ea110
scope: Tier 1 offline synthetic comparison of defined-risk verticals
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
evidence: synthetic
---

# Debit and credit vertical benchmark

```sh
gelt-shadow-fleet -op options-debit-credit-bench \
  -fixture /private/inputs/synthetic.json -close-dte 2 \
  -out /private/reports/comparison.json -markdown /private/reports/comparison.md
```

Use the [FLEET-847 synthetic fixture](FLEET-847.md) with all five safety
fields above, `synthetic: true`, positive decimal strings for cash and
spots, and explicit standard, unadjusted 100-share terms for every quoted
OCC. Supply one sorted chain per consecutive NYSE session (2–256 sessions).
The canonical UTC observation must fall within New York trading hours,
including early closes. Future quote clocks invalidate the entire input.
Stale, zero and crossed quotes cannot price a leg. No data collection,
account access, order handling, allocation or qualification occurs.

Only the fixture is required. Use clean absolute paths under private
0700 directories outside repositories. The 8 MiB reader requires an owned,
single-link 0600 regular file and opens with O_NOFOLLOW. Successful stdout
is deterministic JSON plus LF. The optional JSON and Markdown reports
are create-only 0600 files published individually, JSON first. A Markdown
publication error can leave a completed JSON file. Invalid evidence
produces no report.

## Matched comparison

The report binds the exact fixture bytes by SHA-256. Both accounts use
the same captures and scheduled pairs. For each requested IBIT, QQQ or
SPY root, consider adjacent strikes with the same right and expiry at
14–45 calendar DTE. Require a positive natural credit and a natural debit
below strike width. Choose the narrowest pair, then the lowest debit,
then collector order. The nearer strike must be lower for calls or higher
for puts. Debit buys the nearer strike and sells the farther strike.
Credit reverses both legs. Each side buys at ask and sells at bid for
one contract per leg, including at close.

Close on the last pinned NYSE session on or before expiry minus
`-close-dte` (2–44, default 2). Require a future deadline at entry.
Settle all due pairs before allocating in lexical root order. A root
can enter again the session after both sides are flat. Funding skips
can differ. If only one side enters, both wait for its close. Refuse
missing original held quotes, impossible favorable marks and exits
outside the funded payoff bounds. Wide adverse marks remain visible.
At tape end, positions before their deadlines retain collateral and
null close fields.

## Accounting and evidence

Use exact money.Decimal throughout. Charge $0.655 per leg per crossing.
Reserve all four fees up front and expense two on each crossing. Debit
reserves 100 × net debit plus fees, equal to maximum loss. Credit reserves
100 × strike width plus fees. Subtract the segregated premium from that
reserve to obtain maximum loss. Outstanding commitments in each account
are capped at the lesser of starting cash and $250. Free cash stays
nonnegative and reconciles with collateral to starting cash plus closed
net P&L.

Net combines realized P&L after incurred fees and natural liquidation
marks. Drag sums 50 × both legs' combined bid/ask widths at entry and
exit. Natural pricing already includes drag. Efficiency divides net by
peak simultaneous gross collateral. Availability divides jointly priceable
root-sessions by flat, non-closing root-sessions with an in-band contract
and future deadline, before funding. It measures indicative quotes only.
Compliance divides on-time modeled closes by deadlines reached. Zero
denominators produce null. Drawdown measures the maximum percentage
decline from peak session equity, starting with initial cash. Per-root
equity adds that root's P&L to starting cash. Aggregate equity adds all
roots' P&L before measuring drawdown.

The engine retains exact rational quotients. At the report boundary,
JSON encodes availability, compliance, collateral efficiency and drawdown
as base-10 strings with 18 decimal places via `money.NewWireDecimal`,
following the options viability report. Markdown shows six decimal
places. Missing denominators remain JSON null and display as a dash.
USD amounts, leg prices and collateral retain their exact decimal values.
For example, one available pair over three opportunities displays as
`"0.333333333333333333"` in JSON and `0.333333` in Markdown.

The synthetic CLI test uses $500 and SPY calls at strikes 100 and 102.
A $50 debit closes for $75. A $35 credit costs $100 to close. Both close
at 2 DTE with availability and compliance of 1. Selected report fields follow.

| Side | Peak collateral $ | Max loss at entry $ | Fees $ | Drag $ | Net $ | Max DD % |
|---|---:|---:|---:|---:|---:|---:|
| Debit | 52.62 | 52.62 | 2.62 | 20 | 22.38 | 3.262 |
| Credit | 202.62 | 167.62 | 2.62 | 20 | -67.62 | 13.524 |

## Files and checks

- `internal/options/debit_credit_bench.go` and `debit_credit_bench_test.go` implement and test paired calls and puts, cash limits, calendar rolls, missing quotes, clocks, locks, terms, exact ratios and drawdown.
- `cmd/gelt-shadow-fleet/main.go`, `options_debit_credit_bench.go` and `options_debit_credit_bench_test.go` dispatch and test the private CLI, repeatable output and refusal paths.
- `docs/specs/FLEET-850.md` records the protocol and example. The PR records the source identities, review and Linux checks.
