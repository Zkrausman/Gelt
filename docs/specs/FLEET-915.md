---
ticket: FLEET-915
issue: 827
base: e966afe389d756ebc01e0b9faccb9ec7f91024b2
tier: 1
evidence: synthetic
tier3_locked: true
owner_btc_floor: "0.000207247"
activation: false
holdout_accessed: false
---

# Cross-sleeve idle cash comparison

Run `gelt-lifecycle -cross-sleeve-carry fixture.json` alone. Each call compares
three target books for one synthetic bar. The requested mode selects one
row. The command reads no account, prices, policy or credentials. It writes
no state and grants no trading or spending authority.

## Synthetic example

```json
{
  "schema": "gelt.synthetic.cross_sleeve_carry.v1",
  "tier3_locked": true, "owner_btc_floor_segregated": true,
  "mode": "bounded_sector_diversion", "crypto_active": false,
  "uncorrelated_defensive_sector": true, "max_diversion_ratio": "0.50",
  "sweep_apy_pct": "4.25", "tbill_etf": "BIL", "tbill_bps_per_side": 10,
  "min_hold_sessions": 2, "held_sessions": 0,
  "total_equity_usd": "500", "reserve_usd": "50", "core_usd": "225",
  "options_usd": "0", "free_cash_usd": "225", "unsettled_usd": "0",
  "tbill_parked_usd": "0", "diverted_usd": "0"
}
```

The local regular file must fit in 256 KiB. Supply every key exactly once.
The decoder rejects nulls, aliases, extra fields, trailing data and negative
quantities. Monetary amounts, percentages and ratios are plain decimal
strings up to 128 characters. Counts and basis points are JSON integers.
Both safety flags must be true. Invalid input exits with an error and
produces no comparison.

## Accounting and routing

Opening core and options are existing allocations outside the idle sleeve.
After reserve and existing options, half the capital belongs to each sleeve.
Any unallocated core share stays liquid in sweep. Only settled cash beyond
that share can fund crypto, bill parking or diversion. At $500 with the
entire $450 in cash, crypto can use $225 and diversion at most $112.50.
The model includes any new crypto budget in allocated capital. Every book
must satisfy the exact identity
`allocated + diverted + tbill_parked + reserve + free_cash = total_equity`.
Unsettled USD is part of free cash and cannot fund an entry or earn sweep
interest. A release increases both free cash and unsettled USD by the same
gross mark. Costs and interest are separate estimates with no assumed fills,
fee postings or reinvestment. The comparison preserves sub-cent balances
and uses exact fraction strings for recurring daily accrual.

- `broker_usd_sweep` has zero trading cost. One day's simple ACT/365
  accrual equals settled idle USD times the selected APY percentage divided
  by 36,500. Supported percentages are 0.00, 3.50 and 4.25. The example
  earns 153/5840 USD on the full $225 in this row.
- `tbill_etf_carry` parks at least $100 in BIL or SGOV. A 5, 10 or 15 bps
  cost applies per side. The example estimates $0.225 for entry and $0.45
  for a round trip at an unchanged mark. An existing position incurs no
  new drag while held. Switching out reports the exit cost even when the
  destination is sweep. Voluntary exits wait for at least
  `min_hold_sessions` completed sessions, with a minimum of one.
- `bounded_sector_diversion` requires a synthetic assertion of an
  uncorrelated defensive or low-volatility sector. The model does not
  estimate correlations. The ratio must be in [0, 0.50]. The example
  assigns $112.50 and keeps $112.50 liquid. A target below $100 stays in
  sweep. Existing diversions must leave the balance liquid and stay within
  the cap while idle. A switch first exits to pending cash. No new leg
  opens on that bar.

The reserve is exactly $50 when equity reaches $50. Owner inventory of
0.000207247 BTC stays outside the books. Options must be zero below
$2,500 and remain purely synthetic above it. At or below $425 (15% down
from $500), every mode returns `FLATTEN_TO_ZERO` immediately, including
during a minimum hold. No sweep accrues on the halted bar.

Crypto reactivation overrides the hold and any new diversion. The model
schedules the full release within one bar. Outside a breaker, existing
nonzero carry legs below the $10 venue minimum fail closed. Entry requires
$150 plus a synthetic 50 bps cushion, or $150.75. The crypto budget includes
that cushion. The example's $112.50 still liquid after diversion cannot
fund entry. A July 3 release can remain pending over a holiday and weekend.
Only a later input reducing unsettled cash makes proceeds available. The
model neither infers settlement from elapsed bars nor supplies a calendar.

## Changed files and evidence

- `pkg/portfolio/cross_sleeve_carry.go` and `cross_sleeve_carry_test.go`
  implement the exact model and test the three modes, thresholds, reclaim,
  settlement, isolation and conservation.
- `cmd/gelt-lifecycle/main.go`, `route_cross_sleeve.go` and
  `route_cross_sleeve_test.go` wire the command, reuse the nonblocking
  fixture reader and test standalone dispatch, actual main exit codes,
  deterministic output and file guards. The existing portfolio dependency
  reaches the quotes port. The command registers its required read-only
  adapter without calling it.
- `docs/specs/FLEET-915.md` records the contract and example.

Go 1.26.12 passed the focused tests under a three-second deadline and
ordinary and race tests for portfolio, lifecycle and architecture. Full
vet and build passed. These are offline checks only.
