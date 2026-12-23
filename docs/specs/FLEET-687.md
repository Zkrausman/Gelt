---
ticket: FLEET-687
scope: Linux synthetic fault injection
base: 3dc7a43ce2bb6ec59945a984de4c33cf174d71f0
tier3_locked: true
status: blocked-on-suite-duration
---

# ETF and $500 barbell chaos tests

Changes are confined to this report and
`test/chaos_soak/etf_barbell_chaos_test.go` in the existing Linux package.
No production changes, new dependencies, external data or account access.
All prices and histories are invented. These are offline invariants only.

## Contract

- A complete six-symbol ETF control produces six books. Missing calendar,
  interior omission, reversed or duplicated timestamps and stale tail
  reject the whole tape. An ETF tape missing its final session across
  every symbol and a separately shifted crypto clock both reject the
  combined replay without a route or partial reports.
- The private ledger reader lives in package main. Build the local
  shadow command once with module downloads disabled. Run only
  `-op simulate-etf-shadow` on temporary private files with a timezone-only
  environment. Require a valid digest receipt and identical retry before
  injecting a truncated ledger, false lock, repeated ledger key or repeated
  tape key. Require the operator refusal, exit 1, no receipt and byte-identical
  prior ledger. The CLI subprocess is a normal build. In-process tests run
  under the race detector.
- In the enforced barbell, Friday's carried GLD value at 1× is exactly
  $225. On Saturday BTC marks at $150. With $50 reserve the $500 account
  hits $425 and 15% drawdown simultaneously. BTC flattens Sunday. Its
  recovery clears the episode flags but the halt stays latched. GLD
  flattens Monday, causing a second episode. Assert both dates, no
  reentry and exact 3× proceeds. A $4.006 GLD open gives exactly $10
  gross at 3×. One unit of 10^-18 below that price must invalidate the
  entire replay, including earlier fee cases.
- Use the existing checked-in Small500 policy, lifecycle journal,
  in-memory synthetic router and invented fills. Reprice a single BTC
  unit while ETH plus cash contributes $275. Below $2,500 the capital
  lock applies. At and above $2,500 Tier 3 still blocks execution.
  Cross the boundary both ways and return to $500 without new fills,
  reserve use or owner inventory changes.

## Timing boundary

On the clean base before any edits, an uncached race run of the existing
package passed in 14.881 s package time (20.382 s wall). A second run
took 15.045 s (16.023 s wall). Existing TestSmall500V52GapRestart alone
took 9.36 s. The requested full-package limit is strictly under 5 s.
No existing tests, timing settings or assertions were disabled or reduced.

## Verification

Linux Go 1.26.8, GOMAXPROCS=2, GOFLAGS=-buildvcs=false, disk GOTMPDIR,
offline modules and shared heavy-test lock. Timings exclude lock waits.
The first fixture expected just Saturday's episode. The Sunday recovery
and Monday sale correctly created a second one. The updated oracle checks
both episodes and exact proceeds. Initial lint flagged a directory chmod
and deprecated runtime.GOROOT. The test now creates a private subdirectory
and resolves the Go tool on PATH.

| Final local check | Result |
|---|---|
| `go test -p 2 -race -count=1 -run '^TestETF687' ./test/chaos_soak/...` | PASS, 3.420 s package, 4.323 s wall |
| `go test -p 2 -race -count=1 ./test/chaos_soak/...` | PASS, 16.945 s package, 17.880 s wall. Duration gate unmet |
| `go test -p 2 -count=1 -run '^TestArchitecture$' ./test/archcheck` | PASS, no new islands or layer inversions. Nine existing islands remain |
| `go vet -p 2 ./test/chaos_soak/...` | PASS |
| `golangci-lint run --new-from-rev=origin/master ./test/chaos_soak/...` | v2.15.0, zero issues |

The timing target remains blocked. No production contract failure was
observed in the exercised scenarios. No merge or operational readiness claim.

## Independent review correction

The single Luna max review of `df0582f384e99129d62063f26e261e7adf554b33`
identified a coverage gap. The original sequence passed while supplying
only BTC and ETH marks, proving the reported lock but never challenging
an option route. The correction adds a matched ETF control on copies of
each marked book. An invented option mark in its place must reject the
whole close without settlement, inventory or output. The forbidden
allocation stage must return ErrTier3 at every equity. This tests the
public Small500 router contract. There is no option execution transport.
The isolated option test passed under race in 1.444 s. The table above
records the post-correction checks. No second review.
