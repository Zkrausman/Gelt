---
title: "FLEET-714 — Read-only shadow morning digest"
status: implemented
scope: offline synthetic verification
tier3_locked: true
activation: false
---

## Operator contract

Run `gelt-shadow-fleet -op daily-digest -shadow-root /absolute/private/root`.
JSON is the default. Use `-format md` for the morning brief. An optional
`-watch-file /absolute/private/watch` reports only the unique active OCC
count under the collector's 1–45 day window and 64-symbol limit. The digest
accepts no collection flags, credentials, network endpoints or destinations.
All output goes to stdout after validation. Failures give a generic diagnostic.

## What the clocks measure

* Crypto uses the UTC opening date of the last completed daily bar. Only a
  current sleeve from today's midnight close counts as fresh. The forward
  publisher's relative `current` pointer is read twice as metadata. The reader
  reconstructs a direct sibling name from its validated UTC generation and
  opens `state/forward/close-<seconds>/fleet.export.json` without traversing
  the link. Neither sleeve IDs nor balances leave the reader.
* ETF reports the last completed NYSE session in `etf-forward/etf.forward.json`.
  It checks the full six-book ledger and displays the $225 book at 5 bps,
  including cash, target and equity rounded directly to decimal cents.
* Options counts rows across all indicative snapshots with the latest UTC
  publication date, including repeated contracts across captures. It shows
  sorted roots and the newest quote date independently. A current inventory
  requires all three roots and dates covering the last completed session.
  Any older quote in that inventory makes it stale. Otherwise quote freshness
  remains unavailable. There is no inferred capture time, usable price,
  OPRA coverage, fill or return. The $2,500.00 threshold grants no authority.
* Missing publications are unavailable. The pinned exchange calendar handles
  holidays and early closes. Outside coverage, session status is unavailable.
  Each embedded qualification file must match its SHA-256 pin. All three
  remain NOT_QUALIFIED under ROUTE_SHADOW_ONLY with Tier 3 locked.

## Boundaries and changed files

`cmd/gelt-shadow-fleet/main.go` dispatches the operation before the collector.
`daily_digest.go` in the same directory pins non-link directories outside Git
trees and requires owned 0700 roots and descendants. Reads require owned
single-link 0600 regular files. Limits are 8 MiB for crypto, 512 KiB for ETF,
16 KiB for a watch file and 256 hash-named option files of up to 8 MiB each
and 128 MiB total. Unsafe inputs prevent output.

`cmd/gelt-shadow-fleet/daily_digest_test.go` exercises calendar transitions,
quotient rendering, inventory ordering, stale quotes and refusal cases.
`test/shadow_e2e/daily_digest_e2e_test.go` builds the CLI offline and checks
both formats, redaction, unchanged trees and symlink refusal with one shared
five-second execution deadline. All roots and publications are synthetic.

## Verification

On Linux with Go 1.26.12 the compiled CLI test passed in 1.36 s including
the build. The following targeted race suite passed, as did repository vet,
build, patch lint, text-mode vulnerability checks and both full Go suites
(standard and race, two packages at a time under the shared lock).

```sh
go test -race -p 2 ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
```

No operational roots, provider accounts or sealed data were used to verify
the digest. The test proves the synthetic reader contract only.
