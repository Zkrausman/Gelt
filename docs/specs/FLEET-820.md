---
ticket: FLEET-820
issue: 650
base: fee3d44e126f2425ee4e87f400f67f9fceed3413
preregistration_base: e06ad4f84b3af96b3a95569b11fbb66d12d17a0d
scope: Offline ETF parking on vetoed equity winners
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 43 preregistration

Does investing an otherwise vetoed ETF allocation improve whole-account
net return and maximum drawdown over 0% cash after both sides of each switch?
Freeze four rules before price access. Batch 37 held defenses continuously.
Batch 40 bought SHY even without a positive winner. Here only a rejected
equity winner can use the defensive allocation.

| Rule | Target during an equity veto |
|---|---|
| `control_cash_0pct` | Cash earning zero |
| `veto_gld_only` | GLD |
| `veto_uup_only` | UUP |
| `veto_gld_uup_mom60` | Higher strictly positive 60-session return, GLD on a positive tie, otherwise cash |

Use the frozen six-fund LowVol ranking with 120-session gain and 20-return
variance. Only QQQ, SMH and XLE require SPY strictly above its 200-close
mean. With no positive winner, leave the book empty. Never park after a
failed fill. For open k compare adjusted crisis closes k−1 and k−61.
Use the crisis calendar for both returns. Execute UUP at its aligned crisis
open and GLD at the existing macro open in either role. One GLD position
persists across a role change. Never splice marks or add distribution credits.

## Account and evidence

Reset $500 at the start of the 2022 ETF-only stress and separately for
Coinbase and Alpaca from 2023-03-05 through 2025-09-10. Use Batch 42's
fixed $225 ETF and $225 crypto budgets plus $50 untouched cash. No transfers
or sizing sweep. Keep the 55/20 VolCap breakout and BTC signed variance
gate at 28 returns. Crypto stays idle in 2022. Earlier ETF closes warm up
signals only. Carry the ETF mark on closed dates and flatten at the last open.

Multiply 5 bp ETF and 25 bp crypto per side by 1, 2 and 3. Fund the fee
inside the budget. Require gross entries of at least $100 and $150,
respectively, and sales of at least $10. Sell before buying on a switch.
Switch fees are subsets of total entry and exit costs. At equity ≤ $425 or
drawdown ≥ 15% from the peak including initial capital, latch and flatten
at the available open. Check opening gaps and preview costs before new risk.
A closed ETF position exits on reopening. Never restart within a window.

Compare each arm with the same venue, window and cost control. Net and
drawdown deltas use exact percentage points. Each account metric carries
a 12-place display and a reduced integer numerator/denominator pair.
Use Batch 42's separate nine-place statistical diagnostics, with undefined
values null. Test signed drawdown Pearson < 0.35 on control underwater
dates using unrounded sums. Compute local deflated Sharpe at N=4 only.
The cumulative trial series is unavailable. No promotion or selection,
even if local statistics look favorable.

## Inputs and reproduction

Follow the [Batch 37 input contracts](FLEET-797.md#input-contracts).
Authenticate only these four literal directories under
`$HOME/.local/share/gelt-datalake`. Never enumerate the parent. Reject
timestamps ≥ 1757548800, aliases and sealed paths. Use the [Batch 11
reader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
`inputs()` and `research.factory.ledger.encode` to stage the original
open/close strings in owner-only files. Verify the [Batch 40
digests](FLEET-810.md#inputs-and-reproduction) before replay.

- `trainval-macro-etf-6-1d`
- `trainval-crisis-etf-4-1d`
- `trainval-coinbase-1d-pre20250911`
- `trainval-alpaca-1d-pre20250911`

Build from the checkout root under the shared verification lock. Use
`umask 077` and `work=$(mktemp -d /tmp/gelt-trainval-XXXXXXXX)` for staging.
Run twice with each format and compare bytes before publishing the results.

```sh
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
args=(-veto-crisis-overlay-screen
  -crisis-etf-tape "$HOME/.local/share/gelt-datalake/trainval-crisis-etf-4-1d"
  -etf-tape "$work/macro.json" -coinbase-crypto-tape "$work/coinbase.json"
  -alpaca-crypto-tape "$work/alpaca.json")
"$work/gelt-qualify" "${args[@]}" > "$work/screen.json"
"$work/gelt-qualify" "${args[@]}" -markdown > "$work/screen.md"
```

## Evidence

Commit `a93ae3ba0be28fb7c9682aea2fe68298dae69992` registered and wired
all four rules before price access. Replay used `8283619` after integrating
master with no changes to the registered files. All four manifest and tape
pins matched Batch 40. The final timestamp was 1757462400 on each input.
Two independent invocations per format produced byte-identical files.

| Output | SHA-256 |
|---|---|
| [JSON](../research/batch43-veto-crisis-overlay.json) | `93232b2a7612d5e647c1dc3cc1cb90f4001415971b4ff991f3c68388b044e8cc` |
| [Markdown](../research/batch43-veto-crisis-overlay.md) | `1d6302a9c78a93600a9394ff6fbe7616a579f78c0875985e9a6cf13cd979afe5` |

An independent rational check reconciled fees, deltas and decimal displays
for all 36 accounts. Cash net, drawdown and fees matched Batch 40 in 2022
and Batch 42 on both Train+Val venues at all costs. No breaker tripped.
The last open is liquidation only, leaving 195 actionable 2022 vetoes.

At 2× fees in 2022, UUP gained 3.733 points of net return over cash
and deepened maximum drawdown by 3.188 points. Momentum gained 1.428
points and deepened drawdown by 1.252. GLD lost 5.037 points. Across
the five shared Train+Val veto opens, momentum always chose UUP. Both
lost 0.363 points at 2× on each venue, while GLD gained 0.080 points.
The lowest drawdown correlation was 0.443799109. Reject all three
alternatives and keep the cash control. Cumulative DSR remains unknown.

## Files

- `internal/barbell500/veto_crisis_overlay.go` and its test implement the four paths, accounting and synthetic controls.
- `cmd/gelt-qualify/main.go`, `veto_crisis_overlay.go` and its test wire and exercise both CLI formats.
- This spec, `docs/research/batch43-veto-crisis-overlay.{json,md}` and `docs/research/HYPOTHESIS_LEDGER.md` record the protocol and findings.
