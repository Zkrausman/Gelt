---
ticket: FLEET-648
base: ecd1d67083e996d6575ff1d726efe034851ea08e
scope: public completed candles for offline simulation
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Coinbase Exchange completed candles

## Operator contract

`cmd/gelt-shadow-fleet/operator.go` gates `-op collect-bars` and its flags.
Supply `-timeframe 1h` or `1d`, aligned RFC3339 UTC timestamps ending in Z
for `-from` and `-to`, and `-out` with an absolute clean JSON file path.
Optional `-base-url` asserts exactly `https://api.exchange.coinbase.com`.
There is no configurable destination, proxy, redirect, credential source,
order route or background worker. The operator prints only the cumulative
frame count, final close and tape SHA-256 on success.

The requested interval includes the first bucket open and excludes the
upper bound. Clip the upper bound to the last UTC close at least one
minute old. Refuse an empty interval. Each frame has BTC, ETH, SOL, AVAX,
LINK and LTC against USD in that order. Bar T is bucket open and as_of
is bucket close on the simulation clock. Each bar's provenance records
the actual UTC page receipt after reading the response. Forward accepts
provenance but does not enforce it as an availability clock. Never infer
historical KnownAt from this export or use it as evidence of timely
observation. Independent collections can have different receipt times.

## Source and publication

`internal/shadowfleet/coinbase_feed.go` uses public GET with a User-Agent.
Follow the [Exchange candles contract](https://docs.cdp.coinbase.com/api-reference/exchange-api/rest-api/products/get-product-candles)
and [public rate limits](https://docs.cdp.coinbase.com/exchange/rest-api/rate-limits).
Request up to 300 bucket opens per page, spacing pages by 150 ms.
Require newest-first unique aligned rows, validate any earlier history
before dropping it, and require complete coverage for every product.
Parse numeric OHLCV tokens with money.Decimal and enforce bar invariants.
Cap headers at 32 KiB and responses at 256 KiB. Allow four attempts,
12 seconds each, within 55 seconds per page and three minutes overall.
Transient transport failures, 408, 429 and 5xx use exponential backoff
with jitter and honor Retry-After within the deadline. Report sanitized
classes, status and attempts without response bodies.

`cmd/gelt-shadow-fleet/collect.go` requires a pre-existing private,
owner-controlled directory dedicated to one visible `.json` tape.
Keep exports outside working trees and runtime state. Refuse symlinks,
hard-linked targets, unrelated entries and concurrent writers. Under
a directory lock, verify canonical bytes and every existing frame,
then resume at the final as_of. Refuse prepends, truncation, gaps,
cadence changes, more than 3,650 frames or more than 16 MiB.
A repeat needs no fetch or rewrite. Publish a complete extension by
syncing a private temporary file, rechecking prior bytes, renaming and
syncing the directory. A bounded number of abandoned writer temp files
can remain after interruption. They never supply a cursor.

## Offline evidence

- `internal/shadowfleet/coinbase_feed_test.go` uses loopback fixtures for
  pagination at both cadences, grace, exact decimals, malformed pages,
  transient errors, retry limits, cancellation and redirect refusal.
- `cmd/gelt-shadow-fleet/collect_test.go` exercises operator dispatch with
  mock transport, the simulation and bar decoders, flag isolation,
  path safety, restart, extension and interrupted publication.
- `go test -p 2 -race ./internal/shadowfleet/... ./cmd/gelt-shadow-fleet/... ./test/archcheck`
  passed with invented inputs. Architecture reported no new islands.
- This specification is the sixth changed file. No public data request,
  service launch, account access, live feed or trading validation is
  part of this work. Forward and execution code are unchanged.
