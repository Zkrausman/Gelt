---
ticket: FLEET-937
issue: 880
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Carry-aware lifecycle guard

Run `gelt-lifecycle -carry-guard fixture.json` on a local synthetic sequence.
The standalone command emits one JSON report. It reads no account, writes no
state and makes no lifecycle transitions. Each snapshot supplies full closing
balances. A posting appears as an explicit change in settled cash. A decline
in outstanding claims alone never adds cash. This audit does not infer or
authenticate settlement events.

## Fixture and decisions

Use a regular, single-link JSON file of at most 256 KiB. Symlinks and paths
containing `sealed-holdout-` in any case are refused. The input object requires
`source` equal to `synthetic`, a boolean `prior_breaker_latched` and a nonempty
`snapshots` array. Each row requires the following fields.

- `at` is an RFC 3339 instant with at most nine fractional digits,
  strictly later than the preceding row.
- `tier3_locked` must be true.
- `settled_cash_usd`, `pending_sweep_usd` and `pending_dividend_usd` are
  separate nonnegative balances.
- `etf_value_usd` and `crypto_strategy_value_usd` are nonnegative strategy
  marks excluding owner inventory.
- `owner_btc` must equal 0.000207247. Only `total_btc` above that quantity
  belongs to the strategy. A shortfall invalidates the sequence.

Use plain ASCII without JSON escapes. Amounts accept exact decimal numbers
or decimal strings. Any invalid row withholds the entire report. Settled
cash below $50 fails even if unposted claims cover the difference.

Breaker equity equals settled cash plus the two marks. Book equity adds the
outstanding sweep and dividend balances once. Breaker equity at or below
$425 latches the breaker for the rest of the sequence. To continue a replay,
supply the final `breaker_latched` as the next `prior_breaker_latched`.
A latched row has zero funding capacity. Otherwise `sleeve_available_usd`
is the smaller of $225 and settled cash above $50 for one new sleeve. It
does not limit mark appreciation or authorize trading.

## Files and verification

- `internal/lifecycle/carry_guard.go` and `internal/lifecycle/carry_guard_test.go`
  implement and test the exact balances, custody and latch.
- `cmd/gelt-lifecycle/main.go`, `cmd/gelt-lifecycle/carry_guard_cmd.go` and
  `cmd/gelt-lifecycle/carry_guard_cmd_test.go` isolate the command and test
  deterministic output, path checks and rejected mixtures of modes.
- `docs/specs/FLEET-937.md` records the contract and synthetic evidence.

With $374 in marks, $50 settled and $2 pending, the book is $426 and
breaker equity is $424. Posting both dollars changes breaker equity to
$426 and leaves the latch set. Separately, above the breaker, posting a cent
raises capacity from $150.74 to $150.75 with unchanged book equity.

Run ordinary and race tests for `./internal/lifecycle ./cmd/gelt-lifecycle`
and `python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`
on the committed patch. Full repository verification runs in hosted CI.
