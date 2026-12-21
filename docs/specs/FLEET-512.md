---
ticket: FLEET-512
scope: read-only Linux headless BRK150 observer
evidence: synthetic HTTP and scripted clocks
---

# Independent UTC close and bounded public reads

The FLEET-496 observation at 2026-12-21T00:00:00Z remains a miss.
BTC/USD was unavailable at +35.054s. From 23:55 to 00:05 the admission
count rose from 52 to 55, including two subsequent pair reads. This leaves
one BTC five-minute attempt and no daily GET. No HTTP status or body was
recorded. No recovery, backfill or qualification is claimed.

The former shared client in newAlpacaReadOnlyHTTPClient limited dial, TLS
handshake and response headers individually to five seconds, with a ten
second client timeout, 20 second walkPages context and 25 second session
context. observationReader.page collapsed transport failures into
ErrOptionsReadUnavailable, which sampling.Validate classified as unavailable.
Timing cannot identify the failed phase. Pair success gated daily collection.

## Scope and files

- AGENTS.md records the owner-approved API retry rule.
- pkg/broker/alpaca_observer.go adds observer-only guarded public readers.
  They preserve safe failure categories before decoding. Error excerpts
  use a fixed vocabulary and at most 1,025 input bytes. No headers, request
  URLs or arbitrary text enter logs. The integrated runner retains its clients.
- cmd/gelt-attended/main_linux.go, session_linux.go, retry_linux.go and
  headless_linux.go start the daily read alongside the scheduled pair.
  Each operation gets at most three 15-second attempts within 50 seconds,
  clipped to the slot and session. Waits start at one and two seconds plus
  0–255 ms jitter. Transient network faults and HTTP 408, 429, 500, 502,
  503 and 504 are eligible. A 429 or 503 Retry-After is a minimum.
  If the wait cannot fit, the operation ends. Stop and clock fences apply
  before GETs and publication. No orders, model calls or service changes.

[Alpaca crypto bars](https://docs.alpaca.markets/reference/cryptobars-1)
documents authentication, authorization, rate limiting and internal errors.
The retry set is local policy. Delay parsing follows
[RFC 9110 section 10.2.3](https://www.rfc-editor.org/rfc/rfc9110.html#section-10.2.3).

## Offline evidence

cmd/gelt-attended/headless_linux_test.go and retry_linux_test.go exercise
the headless entry point, cancellation, expiry, clock faults, retry limits,
strict [slot +30s, slot +120s) acceptance, duplicates and seed linkage.
A synthetic target close at +32s survives three BTC pair timeouts. The next
pair stays on cadence. Only a close strictly above the linked 150-day maximum
is LONG. A valid tie or lower close is CASH. Missing evidence is a gap.
pkg/broker/alpaca_observer_test.go uses only synthetic RoundTrippers for
HTTP status, excerpt bounding, delay parsing and transport classification.
Run go test -race ./cmd/gelt-attended ./pkg/broker. No live observation or
running-unit verification is part of this change.
