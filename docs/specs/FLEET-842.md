---
ticket: FLEET-842
issue: 695
scope: Offline ER20 capped-core forward replay and daily comparison
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
owner_btc_floor: "0.000207247"
hard_stop_usd: "425.00"
---

# ER20 capped-core shadow companion

The existing `simulate-barbell-forward` operation accepts
`-strategy er20-capped-core` with the existing private ETF and crypto tape
arguments and output directory. Fixed is the default. Use `-invvol` for
the frozen Batch 45 allocation. Each invocation replays the supplied history
from virtual cash and leaves the last mark open. No service, schedule,
lifecycle decision, broker client, account, owner inventory or spend is added.

## Signal and accounting

At each eligible ETF open, rank the LowVol universe on completed sessions.
Apply the existing SPY defense immediately to QQQ, SMH and XLE, including
incumbents. SPY must exceed its 200-close mean. GLD and TLT remain exempt.
For a new winner, Batch 45 rule `er20_020` requires absolute displacement
over 20 intervals divided by total absolute movement to be at least 0.20.
The window ends at the prior session's close. A failed rotation exits to cash.
A continuing winner needs no new ER test. Reconsider a blocked entry on
the next open. Crypto retains the signed BTC gate and VolCap breakout.

Start with $500 including a $50 untouchable reserve. Fixed uses two $225
budgets. InvVol caps ETF at $225 and leaves any clipped allocation idle.
Use exact Decimal marks and 1x fees. Latch at or below $425 or 85% of peak.
Check before execution and after costs. If new fees trip the latch with
an open-market position remaining, discard the tentative trades and
flatten from the original positions. Carry closed markets and sub-$10
exits until saleable. Recovery cannot clear the latch.

## Receipt and digest

| Mode | Private filename | Strategy |
|---|---|---|
| fixed | `barbell.er20.cappedcore.forward.json` | `barbell500-er20-capped-core-fixed` |
| invvol | `barbell.er20.cappedcore.invvol.forward.json` | `barbell500-er20-capped-core-invvol` |

The canonical 0600 JSON file uses `gelt.barbell.forward.v1` without a trailing
newline. It binds both input SHA-256 values, mode, strategy, locks, status,
UTC first dates, completed bar counts and exclusive crypto end. It reports
state, holdings, breaker trips, two-place equity, reserve and sleeve caps,
six-place maximum drawdown percent and lossless drawdown episodes. Only
ER20 requires the two string fields `owner_btc_floor` and `hard_stop_usd`
shown above. With 121 prior ETF closes, even the first open is eligible.
Its entry fee can put the first trough on the opening date, zero elapsed
sessions from the $500 peak. This exception requires the exact initial ETF
fee and adds no bars. Replacement checks guard history and latched trips.

The digest reads the same private `barbell-forward` directory as capped core,
falling back to direct exports only when that directory is absent. If either
file exists, `companions.er20-capped-core` and the Markdown comparison show
fixed then invvol, with missing rows marked `absent`. Each row has its own
date. ER20 never inherits a capped-core lifecycle action. Both formats omit
the extension when neither file exists. The digest validates receipts and
does not replay tapes.

## Changed files and evidence

- `internal/barbell500/forward_er20.go` and `forward_er20_test.go` implement
  the stepper and synthetic tests. Three 105-day InvVol paths exercise a
  normal rotation, an opening loss and a fee-only trip. Both sleeves are
  flat before historical settlement. Tests compare every exact daily mark
  with the historical executor and the sum, final equity, drawdown and latch
  with Batch 45 replay. Prefixes test the equality boundary, a near miss,
  immediate defense, re-entry, weekends and current-close independence.
  A Monday-start regression with GLD opens of 220 and 242 reproduces a
  missed entry before the pre-roll correction. The expected terminal
  equity is exactly 696685/1334 dollars, compared with $500 before the fix.
- `cmd/gelt-shadow-fleet/barbell500_forward.go` and
  `barbell500_forward_er20_test.go` add selection, publication and validation.
  Synthetic SHA-256 fixtures captured on `a87e3a6` pin all four existing
  receipts and the prior JSON and Markdown digests.
- `cmd/gelt-shadow-fleet/daily_digest_companions.go` and
  `daily_digest_companions_test.go` cover partial publication, scheduled
  precedence, isolation and rejection of unsafe or inconsistent receipts.
- `docs/specs/FLEET-842.md` records the contract. All evidence is synthetic.
  No historical holdout or real forward observations were used.
