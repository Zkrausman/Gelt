---
ticket: FLEET-919
issue: https://github.com/Zkrausman/Gelt/issues/838
base: aaf9c9d9e3b514b7f56b2dd41ebb6c92a288c580
scope: Tier 1 synthetic sweep and 0-3 month T-Bill ETF comparison for FLEET-478
tier3_locked: true
options_live_unlock_usd: "2500.00"
holdout_materialized: false
---

# Compare idle USD carry

Save this synthetic example as a local JSON file. All rates and costs are
illustrative. The calculator makes no claims about broker or fund terms.

```json
{
  "tier3_locked": true,
  "options_live_unlock_usd": "2500.00",
  "cash_usd": ["50.00", "225.00", "500.00", "2500.00"],
  "hold_days": [5, 10, 20, 45, 90, 180],
  "sweep_apy_pct": ["0.00", "3.50", "4.25"],
  "cost_bps_per_side": ["5", "10", "15"],
  "etfs": {
    "BIL": {"net_yield_pct": "4.50", "expense_ratio_pct": "0.15"},
    "SGOV": {"net_yield_pct": "4.25", "expense_ratio_pct": "0.09"}
  }
}
```

Run `python3 ops/paper/broker_sweep_compare.py --fixture example.json`
for JSON or append `--format md` for a Markdown table. Each row compares
one fund with one sweep APY at one balance, cost and horizon. Both formats
sort by symbol, sweep APY, cost, cash and days. Neither grants trading,
options, activation or spending authority.

## Economics

Use linear ACT/365. Prorate both annual percentage inputs over calendar
days without compounding. This approximates a quoted APY. Hold principal
fixed and charge the ETF twice on that amount, once per side. Sweep costs
zero. The expense ratio is informational because the ETF yield is already
net. The model excludes market moves, taxes and other costs.

Let `s = 100 × (net_yield_pct − sweep_apy_pct)` in annual basis points
and `h = 365 × 2 × cost_bps_per_side`. For positive `s`, the ETF first
wins on `minimum_hold_days = floor(h / s) + 1`, even beyond the supplied
horizons. For zero or negative spreads the answer is JSON null or Markdown
`never`. Prefer `tbill_etf` only if `s × hold_days > h`. Ties and losses
prefer `broker_usd_sweep`.

JSON preserves the exact ETF minus sweep dollar difference as
`net_difference_usd_x365 = cash_usd × (s × hold_days − h) / 10000`
with a common denominator of 365. Divide by 365 to obtain dollars.
`net_difference_usd` and the Markdown delta round to cents, half even.
At $50 with 4.50% net, 3.50% sweep and 10 bps per side, days 73 and 74
both display $0.00. Day 73 ties and day 74 earns an extra $0.50 / 365.

## Input bounds

Require exactly the fields and lock values shown, with either or both funds.
Each axis is nonempty with numerically distinct entries. Allow up to 4,096
rows. Days are positive JSON integers through 999,999,999. Other numbers
are unsigned plain decimal strings with up to 16 integer and 16 fractional
digits, no leading padding or exponent. Cash must be positive with at most
two fractional digits. Reject duplicate keys and nonfinite values.

Read one UTF-8 regular file of at most 65,536 bytes and one hard link.
Apply the paper fixture path exclusions and reject symlinks in any component.
Invalid fixtures exit 2 without a report. No external data, holdout, broker
calls, orders, options pricing, runtime wiring or paid services.

## Changed files and evidence

- `ops/paper/broker_sweep_compare.py` implements the reader, model and CLI.
- `ops/paper/test_broker_sweep_compare.py` covers 432 cells, exact boundaries,
  display rounding, locks, invalid data, file safety and deterministic output.
- `docs/specs/FLEET-919.md` records the model, fixture and checks.

`python3 -B -m unittest -v ops.paper.test_broker_sweep_compare` passed
all eight synthetic tests in 0.300 seconds.
