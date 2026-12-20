---
ticket: FLEET-501
scope: Linux offline BTC/USD allocation transitions
status: synthetic
activation: false
---

# Evidence-backed strategy stages

Run `go run ./cmd/gelt-books-fixture --allocation` from the checkout root.
All receipts, positions, clocks and fills are invented. This demonstrates
the software contract only. No hosted execution, real qualification,
model spend, service or Tier 3 path exists here.

## Contract

Provision a fresh FLEET-500 journal with one immutable policy per approval.
The approved synthetic PASS must match the compiled strategy version and
pinned receipt ID. The caller owns the provenance of that attestation,
the complete feed, activity stream, account position and clock. The old
no-argument static fixture remains separate. Its journals without policies
cannot participate in Evaluate. There is no in-place policy change.

Evaluate takes the expected generation, version, as-of time, source and
account snapshot. Backtest events advance candidate to backtest-gated
then shadow. Only settled virtual evidence can advance shadow to
paper-allocated. Replay returns the original receipt without granting
anything. HOLD returns a reason. Stop, account conflict, outstanding intent,
expiry and the book pause prevent advancement. Each event uses the existing
runner lock and one checksummed, synced replacement. A crash before rename
leaves the prior state. After publication the stage, generation, audit
record and reservation recover together. A Tick moves $10 from reserved to
committed in the same snapshot as the original intent. Neither Stop nor
demotion releases funds or initiates a trade. Lookup and terminal
reconciliation remain available. Restore the authoritative snapshot on loss.

The policy window is half-open, intersected with approved 24/7 account
windows. MaxAge limits the latest qualifying close and subsequent buys.
Use net realized return and peak-to-current realized drawdown divided by
declared capital. Drift is shortfall from the policy's reference return.
Compare each fill to its own signal close for adverse slippage, rounded up
in basis points and saturated at 10001. Missing references are incomplete.
Only flat-to-flat trips count toward minimum samples and return gates.
Partial exits update net and drawdown immediately. Slippage and drawdown
can pause an allocated book before the minimum. A pause from synthetic
Paper settlement is terminal for this policy, even after manual unpause.
The deterministic bootstrap uses declared capital and completed trip P/L
for estimation only. No profit-factor division or legacy sizing defaults.

## Files and evidence

- internal/books/allocation_linux.go and books_linux.go bind policy, stages,
  account reservations and Tick admission to the journal.
- internal/books/metrics_linux.go and settle_linux.go separate virtual and
  synthetic Paper observations and fence breaches during reconciliation.
- cmd/gelt-books-fixture/main_linux.go and allocation_linux.go exercise a
  $50 book with a $20 reservation. One $0.198 virtual gain qualifies.
  A synthetic buy and two sells realize a $1.403 loss including $0.003
  fees, exceeding the 200 bp limit. The remaining $10 stays reserved.
  Two runs emitted identical SHA-256
  `129a2569d4263cbd675dd6f3faccf95fa81596a5a009d9c321c12192c12e95a6`.
- cmd/gelt-books-fixture/allocation_linux_test.go and
  internal/books/metrics_linux_test.go cover competing allocations, replay,
  lost replies, partial and final settlement, source mismatch, Stop, stale
  evidence, zero losses, insufficient samples, matched prices and demotion.
