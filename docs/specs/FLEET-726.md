---
ticket: FLEET-726
base: 1e5d6b721437e29e0dc01af8d98587102d791736
scope: offline Cobalt aggregate producer
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Export the Cobalt bench summary

The shadow fleet operator now produces the existing
[read-only Cobalt contract](FLEET-716.md) from eight explicit percentage
values. This is a serializer. It does not run a campaign, discover
evidence, authenticate performance, qualify a strategy or start Cobalt.
The frozen lead status and the separate Train+Val scope are policy labels.
The operator supplies the metrics. No inference from a journal, market
feed or private report is involved.

## Synthetic example

Use a fresh destination inside an owned 0700 directory outside a repository.
The following values are invented solely to exercise the wire format.

```sh
go build -p 2 -o "$scratch/gelt-shadow-fleet" ./cmd/gelt-shadow-fleet
"$scratch/gelt-shadow-fleet" -op export-cobalt-bench \
  -evidence synthetic -lead-net -12.345 -lead-dd 16.50 \
  -batch17-net 0 -batch17-dd 4.5 -batch18-net 9.07 -batch18-dd 0 \
  -batch20-net 10.2 -batch20-dd 7.99 -out "$scratch/bench.json"
```

The destination must be a clean absolute path with a non-hidden .json
filename. On success stdout contains one JSON receipt. Its lowercase
SHA-256 covers all file bytes, including the final newline. The receipt
includes schema, evidence, status, lock and route without any local path.
The file can be selected explicitly at console startup with
`GELT_COBALT_BENCH_SUMMARY`. No environment or service settings are
changed by the exporter.

## Invariants

- All flags are mandatory, exactly once. Unknown flags, mixed operations,
  positional arguments and trailing delimiters are refused. Evidence is
  either synthetic or published. The latter is an operator assertion and
  remains unverified. No numeric defaults.
- Inputs are decimal percentage points. Allow negative net through −100
  inclusive and drawdown magnitudes from 0 to 100 inclusive. Reject
  fractions, exponents, non-finite values and unsupported precision.
  Use exact money parsing before conversion. Quoted output preserves input
  scale up to 18 fractional places with a two-place minimum. Also check
  the consumer's two-place display representation fits its wire limit.
- The policy is fixed to NOT_QUALIFIED, tier3_locked true, ROUTE_SHADOW_ONLY
  and OwnerBTCFloor 0.000207247 BTC outside the strategy. The f8dc7ebc
  lead retains FAIL. The volcap + lowvol rows are Train+Val only.
- Reuse the existing root walk and owner checks. Create a random private
  staging file under os.Root with exclusive creation and O_NOFOLLOW.
  Flush the file, verify its identity, single link, mode and exact bytes,
  recheck the destination parent and atomically rename without replacement.
  Sync the directory before emitting a receipt. A post-rename sync or
  stdout failure can leave a complete file without a receipt. Inspect
  the result before retrying with a new name.

## Changes

- `cmd/gelt-shadow-fleet/barbell500_bench.go` dispatches the new operation
  through the existing bench entry point.
- `cmd/gelt-shadow-fleet/bench_export.go` validates, publishes and receipts
  the closed summary.
- `cmd/gelt-shadow-fleet/bench_export_test.go` covers syntax, boundaries,
  exact bytes, private destinations, existing files and competing writers.
- `test/shadow_e2e/cobalt_bench_export_e2e_test.go` passes the compiled
  command's file directly to NewCobaltConsole and checks its API and page.
- `docs/specs/FLEET-726.md` records this contract and evidence.

## Verification

The requested race suite passed. One blind review identified a proof
gap in the initial API and page-source checks. The corrected test runs
the served renderer in Node against the actual API response. An
in-memory mutation forcing the unavailable branch failed the new
assertion. The optional full-document check uses the pinned Playwright
package with sandboxed Chrome and fulfills requests in memory. No
listener or live console is required. The test fixtures use private
temporary directories and invented percentage points only.

The browser-enabled test passed in 2.25 seconds including the local
build. The compiled export and console check took 1.31 seconds. The
four-second guard covers the compiled operation and renderer, excluding
compiler cache setup. The actual strip showed NOT_QUALIFIED, all four
metric pairs, the separate owner floor, locked route, historical FAIL
and Train+Val labels. The browser check also rejected UNAVAILABLE.
No real reports, market data, orders or runtime activation were used.

```sh
go test -race -p 2 ./cmd/gelt-shadow-fleet/... ./pkg/server/... ./test/shadow_e2e/... ./test/archcheck/...
GELT_TEST_BENCH_BROWSER=1 go test -count=1 -race -p 2 -run '^TestCobaltBenchExportRoundTrip$' -v ./test/shadow_e2e/...
```
