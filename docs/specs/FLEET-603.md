---
ticket: FLEET-603
base: 2038bab35d62406d460d02f2c7417d98991bfa7b
scope: Tier 1 synthetic execution and shadow fleet tests
activation: false
---

# Execution and shadow fleet edge cases

`internal/execsim/edge_test.go` adds three tests and nine subtests.
Zero crossing liquidity, missing time and a crossing quote one nanosecond
older than the decision quote return invalid quote and an empty report.
Staleness is relative to the ordered prefix. The simulator has no wall-clock
age cutoff. At full sell participation, 9,999 bps of impact leaves a positive
price, while 10,000 and 10,001 bps fail. The model accepts a representable
100% taker fee. Negative costs and a fee outside the decimal report range
fail. No separate fee ceiling is asserted.

A synthetic purchase and partial sale produce byte-identical JSON when
repeated. After each fill, cash computed from receipts plus open basis from
FIFO accounting equals initial cash plus realized P&L exactly.

`internal/shadowfleet/edge_test.go` adds four Linux tests using temporary
replay directories and the two short-window synthetic manifests.

- A competing directory lock returns EWOULDBLOCK before any state write.
  Replay succeeds after release.
- Reversed bars with an identical duplicate yield the chronological
  journals byte for byte. A conflicting duplicate fails before writing.
- A complete corrupt second journal line halts only the affected book
  at the first record despite a newer cached snapshot. The ledger stays intact.
- Eight paired days exercise purchases and exits. Both virtual books end
  flat. Under each of the three closing governor shocks, stressed equity
  less strategy cash equals the shocked value of exactly 0.000207247 BTC.
  The owner lot is separate from strategy holdings in integrated replay.

## Offline verification

`go test -p 2 -count=1 ./internal/execsim/... ./internal/shadowfleet/... ./test/archcheck/...`
passed. Counts from a separate Go 1.26.12 run with `-json` exclude subtests
from the top-level column. Times are seconds on this checkout.

| Package | Top-level | Subtests | Go 1.26.12 JSON | Go 1.26.8 | Go 1.26.8 race |
| --- | ---: | ---: | ---: | ---: | ---: |
| execsim | 9 | 9 | 0.014 | 0.005 | 1.026 |
| shadowfleet | 10 | 0 | 15.331 | 15.317 | 19.091 |
| archcheck | 3 | 0 | 0.273 | 0.294 | 2.274 |

Reachability stayed at 35/47 with 12 existing islands and zero additions.
Local vet, build and new-findings lint passed. The compiled
`gelt-execsim simulate` returned two identical reports and counted two
invalid quotes in four records. The compiled `gelt-shadow-fleet -mode replay`
refused contention and processed both three-bar books after release.
No service, account or production data was used.
