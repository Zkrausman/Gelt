---
ticket: FLEET-918
issue: https://github.com/Zkrausman/Gelt/issues/837
base: e8387b42efa2c3eda22f204620507f4e42074e73
scope: Tier 1 offline watchlist and single-stock membership validation
tier3_locked: true
holdout_materialized: false
---

# Check a single-stock registry

Run `python3 -m research.datalake.pit_equity_registry check --manifest <file>`.
Supply a local UTF-8 JSON object with unique keys. The reader opens each
directory without following links and reuses the [FLEET-912](FLEET-912.md)
single-link regular-file reader with a 1 MiB limit. Success returns a JSON
summary and exits 0. Failure exits 2 with historical permission false and
`SURVIVORSHIP_BIAS_UNPROVEN` for missing or invalid historical proof, or
`INVALID_REGISTRY` for malformed input, file errors and watchlist violations.

Both forms require literal `tier3_locked: true` and `as_of_utc`. Instants use
`YYYY-MM-DDTHH:MM:SS[.ffffff]Z` with hours 00–23 and up to six fractional
digits. Unknown fields fail. The validator checks supplied declarations.
It cannot independently certify liquidity, fractional eligibility, index
history or delisting returns. It runs no backtest and grants no trading access.

## Forward watchlist

Set `mode` to `forward_shadow_only` and `historical_backtest_allowed` to
false. Each entry in the nonempty `watchlist` array requires a unique
`symbol` (one to five uppercase ASCII letters, optionally a dot or hyphen
and one class letter), `liquid_us_equity: true`, a boolean
`fractional_eligible` and an `enrolled_at` instant no later than `as_of_utc`.
Enrollment metadata can describe current shadow registrations. This form
accepts no historical evidence and can never authorize historical research.

## Historical ledger

Set `mode` to `historical_backtest` and request `historical_backtest_allowed`
true. Require a single `symbol` and `index`, inclusive `start` and `end`,
`delisted_tickers_covered: true` and `delisting_return_policy` equal to
`require_delisting_return` (halt if the observed return is unavailable).
Every ordered `membership_intervals` entry repeats both identifiers and
provides inclusive `effective_from` and `effective_to` dates and a
`known_at_utc` instant no later than its first midnight.

Dates are UTC midnight labels in `YYYY-MM-DD` form. The window and every
span must end on or before the as-of date. The historical as-of instant
must precede 2025-09-11T00:00:00Z. Check publication at full precision
before converting to integer seconds. Advance each inclusive end by one
day for FLEET-912's half-open verifier. A shared date overlaps, while the
next calendar day joins exactly. Reject gaps, reordering and mismatched
identities. Eligibility applies only to the supplied window.

## Scope and evidence

- `research/datalake/pit_equity_registry.py` implements both gates and the CLI.
- `research/datalake/test_pit_equity_registry.py` exercises synthetic fixtures,
  UTC boundaries, evidence failures, file safety and sanitized CLI output.
- `docs/specs/FLEET-918.md` records the contract and evidence.

`python3 -B -m unittest -v research.datalake.test_pit_equity_registry`
passed 10 tests in 0.200 seconds. No external market data, network calls,
credentials, orders or spend were needed for validation.
