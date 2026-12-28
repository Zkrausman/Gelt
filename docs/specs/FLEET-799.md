---
ticket: FLEET-799
issue: 611
risk: high
tier: offline
status: candidate
---

# Multi-cycle Barbell Paper fixture replay

## Scope

- `internal/barbellpaper/input.go` and `plan.go` validate receipt envelopes and exact account values.
- `internal/barbellpaper/mock.go`, `lifecycle.go` and `journal.go` track orders, reconcile fills and release claims.
- `cmd/gelt-barbell-paper/main.go` accepts a later balance fixture.
- `internal/barbellpaper/{mock,lifecycle}_test.go` and `cmd/gelt-barbell-paper/main_test.go` exercise state transitions and audit compatibility.
- `docs/specs/FLEET-799.md` extends the [FLEET-796 contract](FLEET-796.md).

Both invvol strategies require locked shadow-only v1 receipts, NOT_QUALIFIED
and $50 reserve. Legacy lowvol keeps the $450 split and original readiness.
`barbell500-lowvol-capped-core-invvol` accepts the 121-close pre-roll and
$150–225 ETF plus $150–300 crypto with combined caps at most $450. Each
Paper target still tops out at $225. Session, minimum, cash and BTC guards
apply to every replan. The CLI defaults to inert dry-run.

## Replay

Use `--dry-run=false --forward book.json --snapshot account.json --mock-replies replies.json --mock-journal DIR`
with a dedicated local directory shared across bars. Each invocation first
settles the preceding batch in submission order, then evaluates new intents.
Supply the latest settled account as `--snapshot`. For a trigger with pending
orders, provide a later `--post-snapshot settled.json` to represent balances
after confirmation. Times are UTC. Free cash allows 2–18 decimal places.

A breaker at or below $425 or a halted receipt requires a terminal lookup
before any sell. An open buy gets an in-process DELETE by broker UUID
(status 204, body null) followed by a fresh GET. Both this lookup and
restart recovery require a terminal state and matching balances before
release. Expired, rejected and explicitly closed partial orders follow
the same checks as canceled and filled orders. A pending cancellation
holds the claim and blocks the exit without issuing another DELETE.
A pending symbol without local claims needs `pending_source` after
`pending_buys`, containing the original `receipt` and opening snapshot
`before` to reconstruct the client ID. Unbound symbols hold. All requests
use scripted RoundTrippers pinned to `https://paper-api.alpaca.markets`.

The normalized lookup body carries ordered `client_order_id`, `symbol`,
`side`, `status`, `id`, `filled_qty`, `filled_avg_price`, `fee_bps` strings.
Use explicit zeros for no fill. Terminal states are filled, canceled,
expired and rejected. A partially_filled lookup needs a trailing boolean
`closed` set to true or a later terminal result. Unknown states hold.
Crypto buys deduct fees in received units and sells in USD. ETF fees are
zero. Keep all net quantity digits beyond the nine-place order precision.
Reconciliation compares the combined exact cash delta and all total
and available positions, including the reserved 0.000207247 BTC.

## Recovery and evidence

A Linux directory lock serializes replay. The checksummed `cycle.json`
stores the source decision, opening balances, order identities and latest
observations. A short fill acknowledgement rules out contradictory later
lookups. A failed cancellation retries only after a fresh lookup confirms
the same open order. The breaker persists across bars until settlement
confirms no remaining position above the owner floor, even if the process
stops between cancellation and the first sell lookup.
Legacy claims missing that evidence and torn markers hold.
Reconciled positive fills retain their original strategy, UTC bar and
client ID. Under the lock, synced temporary files replace `paper.jsonl`
and then the confirmed cycle by atomic rename. Identical replay keys
deduplicate and conflicts hold. Only then are sleeve claims unlinked and
the directory synced. Permanent order markers prevent duplicate submission.

An exact repeat of a sell-only opening snapshot may perform a read-only
lookup. A matching open acknowledgement reports `existing` without
confirming any fill. A legacy sell marker, even empty or torn, blocks a
second submission. A torn marker in an active cycle blocks replay entirely.
An unresolved prior order marks new orders `hold`. A script starting with
the next bar's ID instead of the outstanding ID fails with unused replies.

On base `7a70ba1`, Go 1.26.12 focused race tests passed for
`./internal/barbellpaper ./cmd/gelt-barbell-paper ./test/archcheck`.
The graph reached 50/51 packages with zero new islands, inversions or M2
findings. Scoped vet passed. Fixtures exercised cancellation, partials,
two-sleeve settlement, interruption recovery, sub-cent sale fees and the
direct `--audit-paper-drift shadow.jsonl paper.jsonl` round trip.

On integration base `632d340`, the unchanged FLEET-802
`TestFourPillarBarbellChaosSoak` passed with and without race detection
(13.644 s and 9.856 s package times). Scoped regressions verify that a
repeat lookup leaves journal bytes intact and that a premature next-bar
script cannot replace the prior claim or create another reservation.
