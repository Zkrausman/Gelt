---
ticket: FLEET-560
scope: offline
base: b3b9091e0c2a9069e165881987d9887037331b8b
---

# Read-only venue snapshots

`pkg/broker/venue.go` wraps supplied Alpaca observations and a Coinbase-shaped
fixture. Both expose a BTC/USD close, bid and ask, and USD cash. The adapters
copy only the selected values. Each constructor reads its in-memory mock once
and discards partial data on failure. No credentials, network, refresh, order
methods or account identifiers are required. The caller supplies the pairing
of observations. These snapshots do not establish freshness or buying power.

Prices must be positive and the bid cannot exceed the ask. Cash may be zero.
Missing, unsupported and invalid inputs return separate errors and empty
results. Values use `money.Decimal` throughout normalization. The capability
profiles are synthetic examples, including a $10 Alpaca minimum per repository
guidance. They do not verify provider fees, limits or execution eligibility.
The Tier 3 lock is a constant method and always serializes as true.

## Verification

`pkg/broker/venue_test.go` exercises both constructors through the same three
reader interfaces. It checks exact decimals, crossed quotes one decimal unit
apart at the eighteenth place, transport failures, error classes, method sets,
capability copies and attempted JSON unlock. This spec is the third and final changed file.

On Linux with Go 1.26.12, `GOFLAGS=-buildvcs=false`,
`GOTMPDIR=$HOME/.cache/gotmp` and `GOMAXPROCS=2`,
`go test -p 2 -count=1 ./pkg/broker/... ./test/archcheck/...` passed
(broker 2.321s, archcheck 0.548s). Architecture checks found zero new islands.
