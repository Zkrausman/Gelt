---
ticket: FLEET-502
scope: Linux synthetic allocation journals and M36 local file viewer
status: offline
activation: false
---

# Strategy lifecycle receipts

Run `go run ./cmd/gelt-books-fixture --lifecycle` from the checkout
root. Save stdout as JSON and select it in Paper Journal. The command
uses a disposable synthetic journal. It exercises one manual pause on
btc.momentum revision 2, still paper-allocated at generation 4. Its
virtual realized gain is $0.198 and maximum realized drawdown is $0.
The January 3 UTC sample is stale at the fixture's January 8 observation.
Hosted evidence remains unknown. No operational acceptance is implied.

## Authority and recovery

Only the existing Gelt owner process with the private account directory
and matching account can call the internal allocation journal writer.
The attended observer session controls its own attempt. The phone proxy
permits only its existing manual Paper actions. Neither authenticates a
strategy journal target. There is no UI pause binding, new endpoint,
remote operator, unpause, deployment, or change to global Stop.

Under the shared lock, match the strategy, immutable configuration digest,
expected generation and UTC command time. Persist the pause flag and one
same-stage transition together. An exact replay returns that transition
even after Stop, with directory sync retried before acknowledgement.
A failed write returns no receipt. Recover the same journal and retry the
original command. New invalid commands leave the shared clock, account
conflict flag, reservations and sibling books untouched. A risk demotion
changes stage independently of the manual flag.

## Files and evidence

- `internal/books/{journal,lifecycle}_linux.go` keep static fixtures
  separate and project at most 64 policy books from one verified read.
  Only LONG, CASH or HOLD with a recorded close advances the sample slot.
  A gap retains the previous time. Expiry and policy MaxAge mark stale
  snapshots. Only exits establish realized metrics for each source.
- `cmd/gelt-books-fixture/{main,allocation}_linux.go` and
  `{allocation,lifecycle}_linux_test.go` exercise the CLI, sibling grant,
  concurrent replay, restart, missing journal, authorization, global Stop,
  risk demotion and the noon sample followed by a 13:00 gap.
- `v2/web/components/PaperJournal.tsx`, `v2/web/lib/options-desk.ts`,
  `v2/web/lib/paper-journal.test.ts` and `v2/IMPORT-MANIFEST.json` add
  a local 64 KiB parser and read-only view. Unknown metadata is discarded.
  Selected JSON is unverified and cannot establish current health.
- `tests/research-browser/{lifecycle.json,paper-journal.mjs}` use the
  same export as the Go regression under the existing network restrictions.
  The CLI output SHA-256 is
  `8beb4192bda9c964d2f0c428e121ceb1b2ee08c7b67c1efbecd9bfc91d6899c7`.
