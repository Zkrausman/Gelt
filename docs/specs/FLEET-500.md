---
ticket: FLEET-500
scope: Linux offline BTC/USD shadow books
status: synthetic
activation: false
---

# Isolated strategies on one synthetic account

Run `go run ./cmd/gelt-books-fixture` at the checkout root. The command
creates a temporary private account, reads the pinned native momentum
packet, injects two invented PASS receipts and deletes the fixture directory
on completion. All activity and clocks are synthetic. Neither #322's
example nor these receipts establish real qualification. There is no
transport, launch path, hosted acceptance, promotion or legacy import.
V1 plan names grant no authority.

## Contract

Use one permanent private root per synthetic account across all windows.
Provision once with Init. Keep the permanent account-provisioned directory
beside the journal. A missing snapshot blocks both admission and Init.
Restore authoritative state before lookup if the original ID is lost.
Never delete or replace the account root. Approvals bind
unique strategy IDs to evidence and immutable config digests. BTC/USD is the
only asset. Feed one ordered trailing prefix of finalized hourly closes at
each UTC decision, including the prior 150 midnight closes for BRK150.
The synthetic caller owns time, feed provenance, complete normalized
activity coverage and account snapshots. Input gaps consume the slot.
Pause applies to one ID. Stop is permanent. Preapproved windows are
nonoverlapping, half-open and at most 24 hours each.

Tick evaluates all unpaused books and serializes a single chosen allocation
with Stop under the shared Paper runner lock. Only the first returned
grant represents a synthetic submission. Each window admits at most one.
A $10 buy consumes account cap permanently for the fixture even on cancel.
The cap is at most $90. No proceeds replenish it. Sales use only the
selected settled lot above the supplied minimum or at that minimum.
Require total and available equal 207247 billionths plus all managed BTC
with no open BTC orders. The account remains held across lost replies.

After Stop or expiry, Lookup returns only the original unresolved client ID.
Reconcile accepts one terminal lookup with fewer than 100 activity rows.
Supply the complete stream covering the order. Prior exact activities can
recur. Foreign activity, altered IDs or economics, unbound fees and
position discrepancies latch a conflict. A partial IOC uses its executed
quantity and retains the remaining basis. A virtual fill needs a separate
explicit subsequent event. It never alters the account. Exits use the
last execution time and ID, ordered by time, ID and source. Amounts use
microdollars and billionths of BTC. Net includes allocated entry cost and
exit fees. BTC fees reduce the acquired quantity.

## Files and evidence

- internal/books/books_linux.go validates approvals, samples both rules and
  reserves one fixed market IOC under the account cap.
- internal/books/journal_linux.go locks, checksums, syncs and replaces the
  account snapshot. Recovery opens the original directory.
- internal/books/settle_linux.go separates virtual execution from terminal
  order reconciliation and emits attributable settled exits.
- cmd/gelt-books-fixture/main_linux.go exercises four windows. Two identical
  runs emitted four exits and $20 committed. Output SHA-256 was
  `00a2a0ed87becad1011da4c0090642871e75aed0cfb9a7f14b087af74ec9010d`.
- cmd/gelt-books-fixture/main_linux_test.go passed under the race detector
  with duplicate writers, changed and repeated activities, ownership,
  partial exit, pause, cap, Stop, expiry, corruption and restart fixtures.
