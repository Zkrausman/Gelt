---
ticket: FLEET-800
issue: 612
risk: high
tier: offline
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Quote-aware Barbell Paper replay

## Inputs

The [FLEET-799](FLEET-799.md) CLI still defaults to offline dry-run.
Omit both new flags for the original market planner, order IDs and journals.
To enable collars, run the following with local synthetic JSON fixtures.

```sh
gelt-barbell-paper --forward book.json --snapshot account.json \
  --quotes quotes.json --spread-floors floors.json
```

The quote file has the following ordered format. As for the account and
receipt, JSON whitespace is optional. Use one row per traded symbol.

```json
{"max_age_ms":1000,"quotes":[{"symbol":"ETH/USD","ts_utc":"2025-07-02T21:00:00Z","bid":"99.75","ask":"100","bid_size":"10","ask_size":"10"}]}
```

- Use an integer age window from 1 to 60,000 ms. Compare canonical UTC
  RFC3339Nano instants to the planning snapshot, including a post-snapshot
  when supplied. The age limit is inclusive. Never consult the wall clock.
- Require positive decimal strings exactly representable at nine places
  and a strict bid below ask. Missing symbols, missing fields, invalid
  prices or sizes, stale and future quotes defer the affected routine
  order with `STALE_OR_MISSING_QUOTE`. An empty quotes array is valid.
  Unreadable files, malformed envelopes, duplicate keys or symbols,
  unknown symbols and invalid policies reject the invocation.
- The optional floors file requires quotes and consumes the complete
  [FLEET-795](FLEET-795.md) six-row recommendation with a 200 bps ceiling.
  Check the order, baselines, sample counts, median precision, actions and
  integer increases from each supplied current floor. The producer must
  carry prior floors forward. The CLI does not persist a calibration history.
  BTC and ETH start at 20 bps. The ETF policy is fixed at 20 bps.
  A capped crypto symbol stays vetoed. No audit or recalibration runs here.

## Orders and settlement

For routine entries, trims and rotations, set the collar offset equal to the
maximum accepted spread. `execsim.EvaluateCollar` recomputes the spread.
A breach yields `SPREAD_SPIKE_VETO` and no cash reservation. An accepted
order uses the opposite touch as its limit. Depth is simulation evidence
only. No execution is inferred from the quote. Floor buy quantity to nine
places at the ask, then reserve quantity times limit exactly. Preserve
$50 cash and $225 per-leg targets. Sells retain tradable inventory sizing
after the 0.000207247 BTC floor. Both sides retain venue minima and sessions.

A replacement symbol makes the outgoing sale a routine rotation. Its buy
waits for the original exit to clear. An empty sleeve or a breaker at or
below $425 keeps the immediate priority market exit. The emergency collar
path bypasses spread and depth. Missing prices never fabricate a fill or
delay liquidation. A breaker cancels open buys and resting limits. Otherwise
a resting limit buy is canceled only when its own forward target is empty,
even before any fill. Clear resting limit sells before a priority market
exit so they cannot block settlement. Use verified broker IDs, require a terminal
lookup and reconcile fills and balances before releasing claims or selling
remaining inventory. A pending cancel or mismatched account holds the exit.
Market exits are never canceled.

Limit DTOs carry `qty` and `limit_price` at nine places without notional.
The ID binds the existing decision identity plus type, time in force,
quantity and limit. The checksummed cycle stores the opening quote book
and optional floor receipt so restarts reconstruct the exact claim. For
an external pending limit buy, include `pending_pricing` after
`pending_source` in the trigger snapshot using that same opening book
with the optional receipt under `floors`. Never replace it with later quotes.

Only the in-process scripted transport at `https://paper-api.alpaca.markets`
is available. Short acknowledgements bind the client ID, symbol and side.
Detailed observations must respect quantity, limit and incremental fill
value bounds. Better fills reconcile at actual cost. Existing terminal,
fee, account, cancellation and durable `paper.jsonl` checks still apply.

## Files and verification

- `internal/barbellpaper/collar.go`, `plan.go` and `input.go` implement
  pricing, order identity and account inputs. `journal.go`, `mock.go` and
  `lifecycle.go` preserve the decision and validate submissions and fills.
- `cmd/gelt-barbell-paper/main.go` wires both flags. Both packages add
  `collar_test.go`. No legacy tests, architecture rules or workflows changed.
- Go 1.26.12 ordinary and race tests passed for both packages and
  `./test/archcheck`. Scoped vet and lint passed. The unchanged
  `TestFourPillarBarbellChaosSoak` passed with and without race detection.
  Architecture reached 50/51 with one existing island, no new islands,
  zero inversions and zero M2 findings.
- A standalone compiled replay vetoed the example at 20 bps and accepted
  it at 31 bps. The mock filled 2.250000000 ETH at $99 against a $100
  limit, leaving $277.25. The resulting fill matched one synthetic shadow
  row at zero drift. No broker connection, credentials or activation.
