---
ticket: FLEET-871
issue: 752
scope: Local synthetic quote preflight and spread replay
tier: offline
tier3_locked: true
activation: false
---

# Validate a private quote snapshot before routine planning

Use `gelt-barbell-paper --forward book.json --snapshot snapshot.json --quotes quotes.json`
with synthetic files. Omit pricing flags for the existing market planner.
No quote producer, account access, clock service or transport is required.

## File and schema

Use a local, clean relative or absolute path. The final directory must be
owned by the caller and mode 0700. The existing private directory walk
pins each component without following links and rejects untrusted owners,
writable non-sticky ancestors, Git metadata, the data lake and holdout paths.
Use a non-hidden .json basename. The reader requires a caller-owned,
single-link 0600 regular file of 1 byte through 4 MiB. It verifies the
device, inode and change time again after the bounded read.

For a snapshot at `2025-07-02T21:00:00Z`, this synthetic book is exactly
1,000 ms old and its spread is exactly 20 bps.

```json
{
  "max_age_ms": 1000,
  "quotes": [
    {
      "symbol": "ETH/USD",
      "ts_utc": "2025-07-02T20:59:59Z",
      "bid": "99.9",
      "ask": "100.1",
      "bid_size": "1",
      "ask_size": "1"
    }
  ]
}
```

The ordered [FLEET-800](FLEET-800.md) schema rejects duplicate or extra
fields. Use 1–7 distinct supported symbols and an integer window of
1–60,000 ms. All prices and sizes must be positive decimal strings below
10¹², exactly representable to nine places. Require bid strictly below ask.
Use canonical RFC3339Nano UTC timestamps with Z. Age is snapshot time
minus quote time, inclusive from zero through the configured limit.

## Decisions

The CLI checks every supplied row and requires coverage for each routine
intent. A missing symbol or invalid row rejects the whole routine book
before printing a plan or attempting a mock claim. When a post-snapshot
plans new routine orders, check freshness again at its timestamp.
For settlement only, an explicitly empty book can reconcile unresolved
claims if the plan contains no new orders. Missing quotes keep top-ups
deferred. Settlement alone does not reprice an existing claim. The strict input
policy stays outside saved cycles so replay keeps its original order terms.

The collar uses exact `money.Decimal` values. At the default 20 bps limit,
lowering the example bid by 0.000000001 defers the $225 entry with
`SPREAD_SPIKE_VETO` and reserves no cash. The file and envelope must
still be safe to parse. Breaker and priority-only market exits remain
independent of quote availability and spread. A $425.00 trigger latches
before mock settlement and preserves the full tradable exit subject to
existing session, inventory and reconciliation checks. The $50 reserve,
$225 sleeve limits and 0.000207247 BTC owner floor are unchanged.

## Changed files

- `cmd/gelt-barbell-paper/main.go` and `quotes.go` read and enable the
  private quote input. `quotes_test.go` and `collar_test.go` exercise the
  CLI, file protections, precise time and spread boundaries and breaker.
- `internal/barbellpaper/collar.go`, `plan.go` and `mock.go` enforce the
  book check. `collar_test.go` verifies a missing second leg, a stale post,
  routine deferral and a synthetic BTC exit through the in-process mock.
- `docs/specs/FLEET-871.md` records the contract and evidence.

## Local evidence

- Go 1.26.12 focused race tests passed for both changed packages and
  `./test/archcheck`. Focused vet passed.
- The compiled `TestCappedCorePaperRehearsal` passed with a private
  test umask (077) and test processes using /tmp under the sticky parent.
  The default group-writable scratch ancestry was rejected as intended.
  The rehearsal verifies that an empty book defers the BTC top-up while
  the earlier GLD and BTC fills settle.
- The compiled Python capped-core replay to healthcheck passed. So did
  32 diff-guard fixtures, 138 research unit tests, and 103 frozen
  paper2agent tests with three subtests.
- These checks use synthetic records and in-process mock responses.
  They provide no live pricing, execution, activation or spend authority.
