---
type: Specification
title: M13 offline synthetic paper-shadow receipt and journal roundtrip
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

## Scope

`gelt shadow-receipt JOURNAL.json` is a standalone, read-only, deterministic
replay of **explicitly supplied fictional** request, acknowledgment, and fill
records. It does not submit, prepare, route or simulate a provider order, read
credentials/account data, access any default journal, infer fills, or modify
operational shadow state. It opens one supplied regular file on Linux, admits
at most 64 KiB and 16 rows, and emits a single JSON receipt only after whole-input
validation and canonical JSON replay agreement. No file is written by the CLI.

The separate receipt grammar uses an array of flat records. Each record explicitly
sets `synthetic: true`, uses fictional `SYNTH-` order and event identities and a
canonical UTC `recorded_at`. One `REQUEST` declares a `FICTION-` instrument, a
fictional BUY/SELL label, integer quantity and positive integer limit cents. One
optional `ACKNOWLEDGMENT` follows the request and carries no price or quantity.
Each optional `FILL` must follow that acknowledgment and carries its own supplied
quantity and price cents; optional fee cents are retained only when present.
Missing fee is unknown, not zero. This is a narrow fictional limit-record grammar;
quantity is 1–8 and cents 1–1,000 (fee 0–1,000). No bounds are trading policy or
live approval. No P&L, buying power, slippage, settlement or portfolio effect is
calculated. The recorded fill price must be consistent with the fictional limit
and cumulative recorded fill quantity cannot exceed the request.

The returned states are `REQUEST_RECORDED`, `ACKNOWLEDGMENT_RECORDED`,
`PARTIAL_FILL_RECORDED`, and `FULL_FILL_RECORDED`; they describe supplied evidence,
not broker or runtime status. An acknowledgment does not imply a fill. No requested
value is copied into a fill. Repeated events, out-of-order timestamps, wrong order
identity, unknown/duplicate/null fields, invalid record types, overfills, missing
request or acknowledgment, unsupported real identifiers, and malformed bytes fail
closed with no partial success receipt. Zero recorded fill quantity means no fill
quantity was supplied, not that no actual fill could have occurred.

## Reuse and verification

The production offline replay uses `pkg/shadow`'s existing shared
`decodeJournalJSON` array admission and a narrow receipt-specific validator.
Roundtrip canonical serialization is reparsed and compared before receipt output.
The test-only journal persistence step uses the existing `marshalAndReplace`,
`durableReplace` and fresh `readJSON` against isolated temporary paths; it does
not write or repurpose `ShadowTrade` journals and has no runtime writer route.
The committed fixture is fictional, with two distinct fill records, one explicit
zero fee and one absent fee. Tests verify byte-identical durable roundtrips in
separate temporary directories, prefix states, invalid record rejection and CLI unchanged file
bytes, bounds, sanitized errors and one complete output write.

Changed files: `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`,
`cmd/gelt/shadow_receipt.go`, `cmd/gelt/shadow_receipt_test.go`,
`pkg/shadow/synthetic_order_receipt.go`, `pkg/shadow/synthetic_order_receipt_test.go`,
`pkg/shadow/testdata/m13-synthetic-order-journal.json.fixture`, and this report.

Linux Go 1.26.1 focused synthetic receipt/CLI tests, `go build ./...`,
`go vet ./...`, `go test -race ./...` (CLI 57.929s, shadow 9.126s), and
`git diff --check` passed. The committed fixture SHA-256 is
`050f77f4f04cf55059a46d7e2519b72d0953f8c7cb54ca8037f45caac1f742af`.
A fresh compiled executable in an isolated HOME and empty inherited
environment returned the synthetic four-record receipt and static help. No
provider operation was performed. Candidate awaits independent review.
