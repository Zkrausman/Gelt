---
ticket: FLEET-578
scope: Tier 1 offline contract tests
base: 97d2b316c4f02968774f2318677fa5b39e889c96
activation: false
---

# Wire contracts and five-minute replay

The pinned corpus in `testdata/wire_contracts.json` has SHA-256
`cdb1ac14ccf88fde6c8b91f316174fb894213ff64bbc7e9c55eac4e1d3a945bf`.
Its 38 rows and two symbols are local inputs. No sibling checkout,
production change, dependency, provider request or order is required.

## Consumer coverage

- `internal/money/wire_decimal_test.go` checks 10 quoted decimal conversions
  and seven parse cases, including signed zero, rejected scales and the
  128-byte bound. A synthetic day-five buy through shadowfleet uses the
  existing short-window BTC manifest with zero costs to exercise quantity
  truncation before display. The two half ties round away from zero.
- `pkg/notify/router_test.go` requires exact redaction or byte-for-byte
  preservation on all 12 rows.
- `pkg/server/wire_contracts_test.go` checks both Cobalt conversions on
  the first three rows. `pkg/server/wire_contracts_test.js` loads the
  dashboard with a stub DOM and fetch, testing numeric PnL and unavailable
  output for string and null values.
- `research/intake/test_wire_contracts.py` checks Python half-even values
  and nine handoffs through the emitter and a fresh Go registry per raw
  packet and successful emission. A temporary test probe retains the
  configuration that the streaming compiler normally strips.

## Replay evidence

`test/shadow_e2e/wire_replay_test.go` adds a separate five-minute store
and simulator oracle alongside the existing daily composition test.
Both cover synthetic fills and SQLite persistence. The new test compares
48 writes in chronological, reversed, shuffled/reopened and gap/backfill
runs after sorting by instant and symbol. It checks conservation at every
write and rejects duplicate and conflicting writes without export changes.
BTC holds at bar 11 through the gap while ETH reaches bar 23. Separate
governor cases exercise the exact owner floor and snapshot age bounds.
A stopped journal remains unchanged after reopen and a refused tick. The
unstopped control records both decisions.

Review of `def9c6f` identified that sorting normalized the first three
arrival orders and the gap run exercised only an ETH lead. The fifth
schedule writes all 24 BTC bars before any ETH bar, preserving each
symbol's chronology while testing a BTC lead through the same assertions.

All five exports matched 17,356 bytes and SHA-256
`ba1dd60d2d8497c1244297d1611d75f001e8d973bc9ec233f40cdf48992f9090`.
Realized BTC and ETH PnL were 379/40 and -419/40 USD. The ordered lines
hashed to `89f3103fd5b58c530a8ddbb3a255a450a6f5729127526b4628f185086d09d76b`.

With Go 1.26.12, two workers, warm build cache and uncached tests the first
command took 2.41 seconds with 246,440 KiB peak RSS locally. The remaining
focused checks passed, including two Python tests and the Node probe.
The JavaScript probe requires an explicit Node invocation.

```sh
export GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2
go test -p 2 -count=1 -run 'Test(Replay|Risk|Stop|WireDecimalGoldenContracts|RedactGoldenContracts)$' ./test/shadow_e2e ./internal/money ./pkg/notify
go test -p 2 -run '^TestCobaltWireContracts$' ./pkg/server
python3 -m unittest discover -s research/intake -p test_wire_contracts.py
node --test pkg/server/wire_contracts_test.js
```
