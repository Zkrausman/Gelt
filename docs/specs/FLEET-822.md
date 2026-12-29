---
ticket: FLEET-822
issue: 652
verification_base: 99835baf26e75e2d01e1b89bf54cfeb302ed7879
scope: Offline supervised Paper soak audit
tier3_locked: true
activation: false
---

# Audit execution drift across Paper sessions

```sh
gelt-execsim -paper-soak-kpi shadow.jsonl paper.jsonl --min-fills 2 --evidence evidence.json
```

The operator supplies a positive integer minimum. JSON is the default. Add
`--markdown` for a table. Only PASS exits 0. This command reads local files
and writes to stdout. It does not authorize trading or change safety state.

## Inputs

Each input must be a distinct nonempty regular file of at most 4 MiB.
The CLI uses nonblocking, read-only opens with O_NOFOLLOW on the final
component and compares file identities to reject aliases and hard links.
Use the existing [normalized fill contract](FLEET-785.md). Preserve one
intent per decision across all sessions. The ETF group uses the ETF shadow
symbol list. Crypto covers BTC/USD and ETH/USD. Unknown symbols fail.
A unique strategy, symbol, UTC bar and side can bridge an omitted key.
Conflicting identities never match. Duplicate keys or decision tuples
within a stream and repeated use of a shadow intent invalidate the input.

The optional evidence file is one UTF-8 JSON object with exact field names.
Every field below is required. Duplicate, unknown and null fields fail.
This synthetic example accompanies a BTC buy and QQQ sell.

```json
{
  "tier3_locked": true,
  "btc_balance_history": [
    {"bar_utc":"2025-01-02T15:00:00Z","qty":"0.000207247","available":"0.000207247"},
    {"bar_utc":"2025-01-03T15:00:00Z","qty":"1","available":"0.5"}
  ],
  "order_outcomes": [
    {"idempotency_key":"a","status":"filled","filled_qty":"1"},
    {"idempotency_key":"b","status":"filled","filled_qty":"0.25"}
  ]
}
```

Require a true Tier 3 lock and at least one snapshot. At each distinct UTC
timestamp, total and available BTC must both be at least 0.000207247 BTC.
Available cannot exceed total. This check covers supplied snapshots only.
The normalized rows cannot prove activity between snapshots, completeness
of the history or the provenance of the sidecar.

Require exactly one outcome for each shadow intent, using the key on either
side of a match. A filled order needs positive quantity and a Paper row.
Only a zero-quantity canceled or expired order can explain a missing row
and still pass. Positive fills on cancellation or expiry count as partial.
Any `partial_fill`, rejection (`rejected`), unknown status, negative quantity,
unbound key or conflict fails. Count partial and rejected outcomes from
the supplied evidence. Without evidence these counts are unobserved
and reported as zero, and both safety checks are unproven.

## Decision and output

For each match, take Paper price minus shadow price in basis points of
the shadow decision price (fallback to shadow fill price). Reverse the
price sign for sells. Add Paper minus shadow fee bps and take the absolute
value. Each fill has equal weight. Sum the signed fee differences separately.
Report the median (mean of the middle pair for even counts), nearest-rank
p95 and maximum overall, by sleeve and by side. Empty groups have null
quantiles. Compare exact Decimal values before 12-place display rounding.

For valid streams, omitted evidence yields INSUFFICIENT_EVIDENCE with drift
metrics. Invalid files, malformed evidence or failed checks yield FAIL.
PASS requires all evidence checks, no unmatched Paper rows, at least the
requested number of matches and an overall median at most 10 bps.

Markdown excerpt from the compiled CLI on two synthetic sessions with
absolute drifts of 8 and 12 bps and fee differences of +2 and −1 bps

| Group | Fills | Median bps | p95 bps | Max bps | Fee delta bps |
|---|---:|---:|---:|---:|---:|
| All | 2 | 10.000000000000 | 12.000000000000 | 12.000000000000 | 1.000000000000 |
| ETF | 1 | 12.000000000000 | 12.000000000000 | 12.000000000000 | -1.000000000000 |
| Crypto | 1 | 8.000000000000 | 8.000000000000 | 8.000000000000 | 2.000000000000 |

## Files and verification

- `internal/observer/soak_kpi.go` and `internal/observer/soak_kpi_test.go` implement and test matching, statistics and evidence checks.
- `cmd/gelt-execsim/main.go`, `cmd/gelt-execsim/soak_kpi_cmd.go` and `cmd/gelt-execsim/soak_kpi_cmd_test.go` provide dispatch, fixture guards, output and CLI tests.
- `docs/specs/FLEET-822.md` records the audit contract.

On Go 1.26.12, nine focused soak tests passed. Standard and race tests
passed for `./internal/observer`, `./cmd/gelt-execsim` and `./test/archcheck`.
Scoped vet and new-issue lint passed for the first two packages.

The compiled CLI emitted byte-identical JSON on repeat and the table above.
A median just over 10 bps failed even though it displayed as 10.000000000000.
A below-floor available balance failed. Omitted evidence returned
INSUFFICIENT_EVIDENCE. Each nonpassing case exited 1. Linux strace recorded
zero network calls and the synthetic input bytes remained unchanged.
