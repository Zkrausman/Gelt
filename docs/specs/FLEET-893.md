---
title: "FLEET-893 — Synthetic debit vertical roll and exit viability"
issue: 796
tier: 1
evidence: synthetic
---

## Scope

`gelt-shadow-fleet options-roll-viability --snapshots-dir /absolute/private/dir [--format json|md]`
writes one read-only diagnostic to stdout. JSON is the default. Malformed
inputs exit nonzero with no report. A valid but impaired scenario returns
a report with `viable: false`. All results are synthetic, indicative and
`NOT_QUALIFIED`. Standard 100-share contracts are an assumption. There
is no execution, fill evidence, credential input or network path.
`ROUTE_SHADOW_ONLY`, `tier3_locked: true` and
`options_live_unlock_usd: "2500.00"` remain in force.

## Synthetic inputs

Use an owned 0700 directory outside repositories with only single-link,
owned 0600 regular files. No symlinks. Supply `roll.json` (32 KiB maximum)
and 2–256 snapshots (8 MiB each, 128 MiB total). For example, replace
each placeholder with the lowercase SHA-256 of the exact snapshot bytes.

```json
{
  "synthetic": true,
  "close_dte": 14,
  "fee_per_leg_contract": "0.655",
  "max_move_usd_per_share": "0.70",
  "max_zero_bid_ratio": "0",
  "max_wide_spread_ratio": "0.1",
  "snapshots": ["<first>.json", "<roll>.json", "<final>.json"]
}
```

All seven keys are required. Use positive fee and move bounds, ratios
in [0, 1], and integer close DTE in [2, 44]. Decimal inputs are strings
with up to 16 digits on each side of the decimal point. List consecutive
pinned NYSE sessions in chronological order. The reader never reorders
the list. It validates the whole series, including unselected quotes.

Use canonical compact collector JSON without a trailing newline, sorted by
unpadded OCC symbol. Quote timestamps must match UTC midnight on the
snapshot date. An example first session follows.

```json
{"utc_date":"2025-02-06","feed":"indicative","quotes":[{"symbol":"SPY250221C00100000","bid":"2","ask":"2.05","timestamp":"2025-02-06T00:00:00Z"},{"symbol":"SPY250221C00105000","bid":"1","ask":"1.05","timestamp":"2025-02-06T00:00:00Z"}]}
```

For this example roll on February 7 at 14 DTE and use February 10 as
the final session. Include both held and replacement pairs on
the roll date and the replacement on the next session. Update dates and
timestamps together. See `rollFixtureDir` for a complete nine-session case.

## Gate

- For each supplied root (IBIT, QQQ, SPY), choose the first eligible
  adjacent same-expiry call or put pair on day one. Buy the lower call
  or higher put. Require positive bids, acceptable spreads and a natural
  debit strictly between zero and the strike width. Entries and same-right
  replacements require 14–45 DTE above the close threshold.
- Match both original strikes, expiry, right and root through every session.
  Close at the first observation at or below the threshold or the final
  observation if earlier. Require at least 2 DTE, a positive long bid
  and natural credit between zero and wing width. A nonfinal close must
  have a replacement in that observation. Missing evidence, a late exit or
  no completed roll fails the gate. Costs cover only completed cycles.
- All prices below are USD/share. The natural debit is long ask minus
  short bid. Natural credit is long bid minus short ask. Their difference
  on the entry date measures the round-trip spread. The same difference
  at exit measures slippage from the natural ask to the natural bid.
  Charge the larger width once per cycle plus each positive replacement
  debit less the departing credit, floored at zero per roll. This is a
  conservative friction budget. It excludes directional P&L and gives
  no offset for favorable credit rolls.
- At 1×, 2× and 3×, add four per-leg fees per completed cycle divided by
  100 to the cumulative friction. Compare this required move directly
  with the configured bound. Each debit plus its four fees per share must
  also leave strictly positive payoff room inside the wing width.
- Count all quotes per root, including watched quotes. Classify zero bids
  separately. Positive bids are wide above 25% of ask or $0.50 absolute
  width. Compare both ratios exactly before displaying 18 places.
  Equality passes the move and ratio limits. Every root and stress level
  must pass. All calculations use `money.Decimal`. After those decisions,
  the CLI converts finite amounts to `money.WireDecimal` strings without
  rounding. The CLI test decodes fees, friction, credit and move values
  with the wire reader to catch accidental JSON number output.

## Changed files and evidence

- `pkg/options/roll_viability.go` and `pkg/options/roll_viability_test.go`
  contain the pure Layer 1 gate and synthetic call, put and boundary cases.
- `cmd/gelt-shadow-fleet/main.go`, `cmd/gelt-shadow-fleet/options_roll_viability.go`
  and `cmd/gelt-shadow-fleet/options_roll_viability_test.go` cover dispatch,
  private intake, JSON, Markdown and refusals.
- `docs/specs/FLEET-893.md` records the contract and verification.

The nine-session synthetic SPY case has a $1.05 entry, $0.85 forced
credit at 2 DTE, $0.20 roll debit and $0.50 total friction per share.
Eight fees at $0.655 give required moves of $0.5524, $0.6048 and $0.6572.
Lowering the bound to $0.6571999999999999 fails only 3× and vetoes the
whole report. QQQ and IBIT retain independent results.

```sh
go test -race -p 2 ./pkg/options/... ./cmd/gelt-shadow-fleet/... ./test/archcheck/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
