---
ticket: FLEET-941
issue: https://github.com/Zkrausman/Gelt/issues/889
scope: Tier 1 offline synthetic quote integrity
tier3_locked: true
holdout_accessed: false
---

# Audit a synthetic quote fixture

Run `gelt-shadow-fleet audit-quotes --fixture /absolute/path/quotes.json`.
Use a private 0700 directory outside a checkout and a single-link 0600
JSON file of at most 1 MiB. The existing private reader rejects symlinks.
The path filter blocks sealed holdout names before opening the directory.
The command takes no operation, network, account or output flags.

```json
{
  "synthetic": true,
  "tier3_locked": true,
  "as_of": "2025-02-10T13:00:00Z",
  "max_age_ms": 1000,
  "max_skew_ms": 5,
  "max_spread_bps": "2",
  "reject_locked": true,
  "quotes": [
    {
      "id": "a",
      "symbol": "ABC",
      "timestamp": "2025-02-10T12:59:59Z",
      "bid_usd": "99.99",
      "ask_usd": "100.01"
    }
  ]
}
```

All fields are required. Keys are exact and unique. Use UTC timestamps
ending in Z with up to nine fractional digits. Supply nonnegative integer
millisecond limits within Go duration range and a nonnegative spread limit.
Prices and spread limits accept plain decimal strings or JSON numbers
without exponents. Both safety flags must be true.

## Decision and report

The fixture sets the only clock. Both time limits and the spread ceiling
are inclusive. IDs are unique across the fixture. Timestamps must strictly
increase per uppercase symbol in input order, including interleaved rows.
A backwards timestamp never lowers the last observed maximum. Prices must
be positive and uncrossed. Only explicit `reject_locked: false` accepts a
locked book.

The example passes at the age and spread limits. The result contains
`mid_usd` of `"100"` and `spread_bps` of `"2"`. The midpoint is half the
sum of bid and ask. The spread is `10000 × (ask − bid) / midpoint`. Both use exact decimal arithmetic. Results are strings,
with a reduced fraction for a recurring quotient. A row rejected before
pricing has no derived values.

Exit 0 requires every row to pass. On quote failure the command exits 1
with a JSON report containing the first reason per failing row, ordered
rows and per-symbol passed and failed counts. Malformed or unsafe input
exits 1 without a report. This standalone diagnostic grants no trading
authority and changes no default operation or quote reader.

## Files and verification

- `internal/quotes/staleness_guard.go` and `staleness_guard_test.go` cover
  exact arithmetic, nanosecond boundaries, policy validity, sequence
  checks, global ID collisions and symbol totals.
- `cmd/gelt-shadow-fleet/main.go` dispatches the leading subcommand to
  `quote_guard_cmd.go`. Its companion `quote_guard_cmd_test.go` exercises
  the entry point with synthetic files, both exit codes, malformed
  evidence, path refusals and mixed operations.
- `docs/specs/FLEET-941.md` records the fixture and verification contract.

Run ordinary and race tests for `./internal/quotes ./cmd/gelt-shadow-fleet`
and `python3 scripts/diff_guard.py BASE HEAD` on the committed change.
The PR records exact revisions, local results and hosted checks.
