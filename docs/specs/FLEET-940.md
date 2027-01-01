---
ticket: FLEET-940
issue: 888
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# After-tax carry comparison

Run `gelt-lifecycle -after-tax-carry fixture.json` alone. Supply one hypothetical
BIL or SGOV scenario per run. All rates and the exemption are fixture
assumptions. The comparison makes no claim about eligibility or current
yields and provides no tax advice. It reads no account, makes no network
calls, writes no state and grants no trading authority.

```json
{
  "principal_usd": "36500",
  "sweep_apy": 0.04,
  "tbill_yield": 0.041,
  "tbill_expense_ratio": 0.001,
  "round_trip_bps": 10,
  "federal_tax_rate": 0.25,
  "state_tax_rate": 0.133,
  "hold_days": 90,
  "treasury_exempt_pct": 0.95,
  "tier3_locked": true
}
```

All ten fields are required exactly once. Use a single local regular file
of at most 256 KiB. Symlinks, multiple hard links and paths containing
`sealed-holdout-` in any case are refused. Use decimal numbers or decimal
strings with at most 128 characters in normalized form. Principal must be
positive. All rates and the exempt fraction range from 0 to 1 inclusive.
Round-trip basis points range from 0 to 10,000 inclusive. Days must be a
positive JSON integer fitting int64 and the lock must be true.

## Calculation

Treat both annual inputs as simple ACT/365 rates without reinvestment.
For sweep income apply federal and state rates to the full yield. For
the ETF subtract the annual expense ratio from gross yield first. Apply
the federal rate to all remaining income and the state rate only to its
nonexempt fraction. Add the applicable tax rates, capped at 100% of
positive income. A negative yield after expenses survives in full with
no assumed tax credit.

Let S and B be those annual after-tax rates, P the principal, t the
holding days divided by 365 and C the round-trip basis points divided by
10,000. The sweep requires no trade. The ETF pays one nondeductible
round-trip cost on opening principal, with no per-side multiplier.

- Sweep net USD is P × S × t. ETF net USD is P × (B × t − C).
- Each annualized net APY is net USD divided by P × t, expressed as a
  fraction. Compare unrounded USD amounts to select sweep, tbill or tie.
- For B > S, breakeven is exactly 365 × C / (B − S) days. Equal rates
  with no cost tie from day zero. Otherwise B ≤ S has no payback at a
  positive horizon and emits null. No division uses a zero spread.

USD and APY use JSON numbers for terminating decimals and reduced fraction
strings for recurring values. Breakeven days use exact decimal or fraction
text, since a small spread can produce a duration beyond the journal amount
limit. In the example the sweep nets $222.12,
the ETF nets $231.106 after $36.50 of cost, and breakeven is 182500/2527
days. The ETF wins at 90 days. At five days the sweep wins.

## Changed files and evidence

- `pkg/portfolio/after_tax_carry.go` decodes the fixture and compares both legs.
  `pkg/portfolio/after_tax_carry_test.go` checks the 0%, 5%, 9.3% and 13.3%
  state assumptions across 5, 10, 30, 90 and 365 days, bounds, no payback,
  the day-10 crossing and an exact sub-cent win.
- `cmd/gelt-lifecycle/main.go` isolates the flag. The local reader and JSON
  output live in `cmd/gelt-lifecycle/after_tax_carry_cmd.go`.
  `cmd/gelt-lifecycle/after_tax_carry_cmd_test.go` checks deterministic
  output, both flag forms, invalid inputs, mixed commands and path guards.
- `docs/specs/FLEET-940.md` records the model and synthetic examples.

Verify `./pkg/portfolio ./cmd/gelt-lifecycle` with ordinary and race tests.
Run `python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`
on the committed changes. Full repository checks run in hosted CI.
