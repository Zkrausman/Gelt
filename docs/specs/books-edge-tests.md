---
ticket: FLEET-614
base: f45c63827050d87060c4bbcfe9427bacd7d88382
scope: Linux synthetic books tests
activation: false
---

# Books edge tests

Only `internal/books/edge_linux_test.go` and this note changed. Tests use
the synthetic-only BTC rule fixture, fixed UTC times and private directories
under `t.TempDir()`. No order is requested or created.

## Observed contracts

- Initialization holds empty plans, zero or sub-ticket capital and reserves
  that are not whole tickets. The minimum valid book starts flat with one
  ticket of cash in each independent balance.
- The journal appends decisions, virtual fills and transitions inside a
  checksummed snapshot. Reopening and repeating a fill leaves the bytes
  unchanged. Independent replays produce identical snapshots. Short headers,
  truncated or malformed JSON and checksum mismatches block reads and
  updates without replacing the damaged fixture.
- Backtest evaluations advance candidate to gated to shadow. A virtual fill
  must follow its decision. A completed flat round trip allows one synthetic
  allocation at the exact account cap with zero committed funds. Repeating
  the evaluation returns the original receipt. Sample freshness and buy
  eligibility each include their age limit. The policy end is exclusive.
- Books use integer microdollars and billionths of BTC. The fee-free virtual
  round trip returns all cash with zero PnL. A separate partial settlement
  retains the last microdollar of basis until the final sale, counting each
  supplied fee once and preserving cash plus basis throughout.

## Verification

On Linux with Go 1.26.12, `go test -p 2 -race -count=1 ./internal/books/...`
passed in 1.635s. Repeating with `-v -run '^TestEdgeBook'` passed four new
top-level tests and eight named subtests in 1.407s.

`go test -p 2 -count=1 -v ./test/archcheck/...` passed. M1, W and 17 were
zero. Reachability stayed at 35/47 with 12 existing islands and no additions.
