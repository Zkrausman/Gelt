---
ticket: FLEET-880
issue: https://github.com/Zkrausman/Gelt/issues/765
base: de48c29c61529848103dbdd9fc4e93d7b6047425
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
holdout_accessed: false
---

# Replay collar decisions and measure completion

```sh
gelt-barbell-paper --audit-collar-replay /absolute/private/fixture-bundle.json
```

This command reads a single synthetic JSON bundle and writes one canonical
JSON line to stdout. Use a private 0700 directory, safe ancestors and an
owned single-link 0600 file up to 4 MiB. The command rejects symlinks,
mixed modes, malformed evidence and incomplete settlement without emitting
a partial audit. It has no transport, credentials, account lookup, wall
clock, journal, activation or trading authority.

## Fixture contract

Use the following fields in order. Whitespace may vary. Extra fields,
duplicate keys and reordered fields fail the existing canonical decoder.
See `partialBundle` in the engine tests for a complete two-bar example.

- The envelope contains `schema` equal to `gelt.synthetic.collar_replay.v1`,
  `tier3_locked` equal to true and `sessions`, an array of 2–3650 bars.
  Each bar has `forward`, `before`, `book`, `results`, `after` in that order.
- `forward` is the canonical `gelt.barbell.forward.v1` receipt from
  [input.go](../../internal/barbellpaper/input.go). Supply a single
  invvol strategy, strictly increasing UTC midnight bars, synthetic tape
  digests, calendar-consistent counts and dates, locked shadow route,
  reserve, caps, state and sleeve symbols. Empty strings mean empty targets.
  Check the maximum drawdown against the episode dates, peak and trough
  values, and trip state before planning. Exact depth of at least 15%
  requires a trip even after equity recovers. A depth of 14.9999996%
  displays as 15.000000% but does not trip. Legacy receipts without
  episodes use the displayed threshold and must show equity above $425
  when untripped. A recorded forward trip cannot disappear on a later bar.
- Both snapshots contain `at`, `equity`, `free_cash`, `positions`. Use UTC,
  open on the bar date and close strictly later, before the next opening.
  Use decimal strings, two places for equity, two or more for cash.
  Each position has `symbol`, `qty`, `available`, `price`. Supply at least
  nine places for units and exactly nine for price. This settled replay
  requires fully available quantities, explicit BTC/USD inventory of at
  least 0.000207247 BTC and no pending claims. Between bars only marks,
  equity and time can change. The supplied equity is the breaker input.
- `book` contains `max_age_ms` (1–60000) and `quotes`. Each quote supplies
  `symbol`, `ts_utc`, `bid`, `ask`, `bid_size`, `ask_size`. Use canonical
  UTC timestamps and positive decimal strings with bid below ask.
  Include all routine intent symbols. Future or malformed quotes fail.
  An age strictly above the limit anywhere in a routine book refuses
  routine activity for that bar. Priority sales remain eligible.
- `results` contains one terminal mock observation per surviving order in
  planner order, or an empty array. Fields are `client_order_id`, `symbol`,
  `side`, `status`, `id`, `filled_qty`, `filled_avg_price`, `fee_bps` and
  optional `closed`. Bind the deterministic planner ID and a distinct
  synthetic broker UUID. A partial must be closed. A zero-fill expiration
  uses zero quantity, price and fees. Acknowledgements alone cannot settle.
  The existing limit, quantity, status and fee checks apply. Reconcile cash
  and units after every bar, including crypto buy fees in base units and
  sale fees in USD. No fill is inferred from a quote.

The planner caps each sleeve at $225, reserves $50 and defers wide routine
rotations under the existing 20 bps collar. Empty-sleeve and emergency
sales bypass the spread veto. The exchange clock, precision and crypto
minimum still apply. A $425 or lower equity observation or halted receipt
latches liquidation. An off-hours deferral, partial exit or equity rebound
cannot clear it. Require a later reconciled flatten with no strategy units.
This latch lives only in the replay.

## Reading gelt.synthetic.collar_audit.v1

`sessions` counts bars. `deferred_wide_spread` counts routine spread vetoes
and `refused_stale_quote` counts refused routine books. Neither creates a
hypothetical order. `fills` counts nonzero terminal cumulative outcomes
once. For each, measure absolute average-price drift in basis points
against the frozen limit or opening position mark for market sales.
Use the ordinary median and nearest-rank p95.

Use [confirmed-cycle exposure](FLEET-866.md) per bar with orders. Value
both requested and filled quantities at the same frozen reference and sum
gross dollars across sleeves. A zero fill contributes zero completion and
no price sample. A bar without orders contributes neither. Take the median
of exact 10000 × filled / intended ratios and maximum intended minus
filled dollars. Only displayed basis points round to 12 places. Missing
statistics are null. With no orders the maximum unfinished amount is
`"0.00"`. The three invariant flags attest successful validation. They
grant no readiness or qualification.

## Files and verification

- `internal/barbellpaper/collar_replay.go` and `collar_replay_test.go`
  implement the audit and synthetic settlement, rotation and latch cases.
- `cmd/gelt-barbell-paper/collar_replay_cmd.go`, `collar_replay_cmd_test.go`,
  `main.go` and `main_test.go` cover isolated dispatch, private input and
  canonical output. This contract is `docs/specs/FLEET-880.md`.

Go 1.26.12 focused tests with `-run CollarReplay -count=1` passed in
0.043 s and 0.008 s, or 1.269 s and 1.043 s under the race detector.
The complete race runs passed for internal/barbellpaper, the CLI and
test/archcheck. The synthetic half-fill followed by full completion gives
the following output.

```json
{"schema":"gelt.synthetic.collar_audit.v1","sessions":2,"fills":2,"deferred_wide_spread":0,"refused_stale_quote":0,"median_price_drift_bps":"5.000000000000","p95_price_drift_bps":"10.000000000000","median_exposure_completion_bps":"7500.000000000000","max_unfinished_notional_usd":"112.50","breaker_latched_preserved":true,"owner_btc_floor_intact":true,"tier3_locked":true}
```
