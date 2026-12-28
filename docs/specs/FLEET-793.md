---
ticket: FLEET-793
issue: https://github.com/Zkrausman/Gelt/issues/595
base: 16b95f97d116c71b320c6a7e9bd0e2cd2a514ae1
scope: Offline theoretical vertical width and equity thresholds
tier: 1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
options_live_unlock_usd: "2500.00"
evidence: synthetic
observed_status: UNAVAILABLE
---

# Vertical width and the 150 bps limit

**A $75 sleeve fails even a single $0.02 combo spread before fees.**
One spread costs $2 per 100-share contract, or exactly 800/3 bps on $75.
The full entry and exit stress doubles that to 1600/3 bps before fees.
At $500 equity none of the four widths both fits the sleeve and clears
the gate. Observed results remain **UNAVAILABLE**. No recorded chains or
private summaries were used.

## Synthetic frontier

Run from a private 0700 directory outside Git with a new output name.

```sh
gelt-shadow-fleet -op options-width-frontier -equity 500.00 -fee 0.50 \
  -ticks 0.02,0.04,0.05 -out "$PWD/frontier.json"
```

The example uses a synthetic $0.50 fee per leg per side. The Cboe Rule
5.4 penny-tick scenarios in the ticket are model inputs. They establish
no venue eligibility, price improvement, market depth or executable quote.
Each row applies to debit and credit under the full-width loss ceiling.
The four width columns show a lower bound on round-trip drag in bps.

| Combo USD | Fee tier | Drag USD | $1 | $2 | $3 | $5 | Continuous width USD | Equity at threshold USD |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 0.02 | 1× | 6 | 600 | 300 | 200 | 120 | 4 | 2,680.00 |
| 0.02 | 2× | 8 | 800 | 400 | 800/3 | 160 | 16/3 | 3,582.23 |
| 0.04 | 1× | 10 | 1,000 | 500 | 1000/3 | 200 | 20/3 | 4,457.78 |
| 0.04 | 2× | 12 | 1,200 | 600 | 400 | 240 | 8 | 5,360.00 |
| 0.05 | 1× | 12 | 1,200 | 600 | 400 | 240 | 8 | 5,346.67 |
| 0.05 | 2× | 14 | 1,400 | 700 | 1400/3 | 280 | 28/3 | 6,248.89 |

Only the first row meets the necessary bound at a tested width. Its
continuous lower bound is $4. The first grid point satisfying that bound
is **$5**, requiring **$3,346.67** to reserve the full $502 at 15%.
At 2× fees the $5 drag floor is already 160 bps. A null tested minimum
means no grid width meets the selected threshold.

**The 120 bps floor does not establish clearance.** For the same $5
width and $6 drag, a 50% synthetic premium gives $250 of maximum loss
and 240 bps in either direction. At 80%, the debit has $400 of loss,
exactly 150 bps and $402 of reserve, requiring $2,680 in equity.
The corresponding credit has $100 of loss and fails at 600 bps.

## Exact model

Let W be strike distance in dollars, S the natural combo bid-ask width
per share, f the fee per leg per side and k the fee multiplier. Assume
one standard 100-share contract per leg in the synthetic grid.

- Fees F = 4 × k × f. The [FLEET-783](FLEET-783.md) conservative stress
  charges the full combo width once at entry and once at exit, so
  round-trip drag D = 2 × 100 × S + F. S already includes both legs.
- Without premiums, use gross width as an upper bound on pre-cost
  maximum loss. This yields the lowest drag ratio possible under this
  bound. Passing it cannot establish that a particular vertical clears.
  With threshold_basis BOUND_ONLY, use L = 100W for the bound and
  R = 100W + F for gross funding. Only meets_150_bps_bound can be
  true. max_loss_usd and drag_bps_of_max_loss stay null and
  clears_150_bps_gate stays false. All minima refer to this bound.
- Optional `-premium-pct P` supplies a synthetic premium as a percent
  of width, strictly between 0 and 100. This selects threshold_basis
  SYNTHETIC_PREMIUM. Debit L = PW and R = PW + F.
  Credit L = (100 − P)W and R = 100W + F. Never fund gross collateral
  with credit. Fees enter the cash reserve and the drag numerator.
  Including fees in the loss denominator would dilute measured drag.
- Drag bps = 10,000D / L. The inclusive test is 10,000D ≤ 150L.
  With a = L / W, the continuous minimum is W* = 10,000D / (150a).
  The minimum account at width W is R(W) / 0.15. Evaluate this at W*
  and again at the first grid width meeting that threshold. Check funding separately
  with R(W) ≤ 0.15 × equity. All decisions use exact money.Decimal.
- The CLI rounds minimum equity upward to cents and minimum width upward
  to 18 places. Other WireDecimal strings use 18 places for bps, 16 for
  fees, drag, reserves and median comparisons, four for sleeve dollars,
  and two for equity, premium percent, loss, grid widths and ticks.
- Equity below $2,500 always yields LOCKED_BELOW_2500_USD. Equity at or
  above it yields TIER3_LOCKED. Neither arithmetic test changes the
  shadow route, qualification, live gate or trading authority.

## Optional comparison

Supply positive equity and a nonnegative fee, using zero for a fee-free
control. Omit ticks for the full grid or supply a unique subset. The
optional `-summaries` argument is an inline JSON array up to 8 KiB.
Use this field order and quoted decimal values. This example is invented.

```json
[{"evidence":"SYNTHETIC","feed":"indicative","contract_terms_status":"VERIFIED_STANDARD_CONTRACTS","root":"SPY","width_usd":"3.00","pairs":2,"median_natural_combo_usd":"0.035"}]
```

Use one evidence type and one positive median and pair count per unique
SPY/QQQ/IBIT and grid width, up to 12 rows. The median measures matched
natural combo widths in dollars per share. Single-leg corpus bps and
fee-inclusive viability percentages cannot supply it. Each comparison
subtracts the theoretical tick from the supplied median. Synthetic rows
keep observed status UNAVAILABLE. RECORDED_INDICATIVE yields
SUPPLIED_SUMMARY_ONLY. Input checks cannot authenticate the underlying
observations. Comparisons never change the theoretical grid or gates.

## Files and evidence

- `internal/options/width_frontier.go` and `width_frontier_test.go` implement
  and test the formulas, monotonicity, refusals and paired boundary
  sweeps in both directions around 150 bps, the cap and $2,500.
- `cmd/gelt-shadow-fleet/options_replay.go` only adds dispatch.
  `options_frontier.go` and `options_frontier_test.go` cover isolated
  flags, wire encoding, mixed-operation refusals and atomic no-replace
  0600 output identical to stdout. This spec records the fixture.
- The standalone Linux CLI returned identical example bytes twice,
  SHA-256 `973f41d7b9946a74677944271dbe45a5bac9606ad8dd91936ea587ed184bc29f`.
  An independent Fraction calculation checked 288 width rows. Ten
  empty-environment runs including two refusals had zero network
  syscalls under strace. Architecture retained 49/50 reachable with
  zero new islands, layer inversions or M1/M2/W findings.
