---
ticket: FLEET-654
base: e1c8b9caa86d75fc7a4e8ef29d2cfbb57cf62d3b
scope: Tier 1 synthetic forward simulation and read-only Cobalt proof
tier3_locked: true
activation: false
---

# Carry v5.2 allocations through the offline forward spine

FLEET-652 introduced the v5.2 manifest evaluator and verified the SOL/BTC
next-open buy, stop sale and restart. This change follows its typed targets
through simulated execution, lifecycle receipts, inert routing and Cobalt.
The proof uses invented daily prices and synthetic historical metrics.
It establishes no real qualification, profitability or activation authority.

## Scope and invariants

- `internal/wiring/wiring.go` binds the v5.1 and v5.2 target rows by
  symbol in book order. Check the entire vector before a sale or purchase.
  Reject duplicates, unknown or missing legs, negative weights, nonzero
  stopped weights and totals above 10000 basis points. Cash retains any
  unallocated weight.
- `internal/wiring/forward.go` applies these weights at the following open
  with the existing exact sizing, fee, slippage, lot and minimum checks.
  The first open and legacy journal-driven books have no pending targets.
  The governor and locked lifecycle policy are unchanged.
- `internal/wiring/summary_test.go` tests reversed rows and invalid vectors.
- `test/shadow_e2e/v52_spine_test.go` runs the finite forward entry point
  against temporary files and checks durable SQLite rows, per-close
  projections, restart and the read-only Cobalt handler. It refuses network
  transport and verifies that a missing Paper fixture still fails closed.

## Invented trajectory

Start with a v5.1 ETH cash book, then hot-load a v5.2 ordered SOL/BTC pair
while retrying the first tick. The pair warms independently. Alternating
ratios produce nine BTC or SOL purchases, each matched to a sale of the
same quantity at the next open. Fees are 25 bps and slippage is 5 bps.

| Pair close | Shadow trades credited | Synthetic decision |
| --- | ---: | --- |
| 28 | 13 | Hold in shadow burn-in |
| 29 | 15 | Promote to a simulated 45% sleeve, owner gate required |
| 30 | 15 | Demote immediately on 11 bps drift while a loss halts the book |
| 31 | 15 | Pause, with only the outstanding BTC exit filled at this open |

The synthetic router never owns the shadow positions. Its only inventory
is the unassigned 0.000207247 BTC owner floor. Sleeve weight plus cash
equals one. The halted book cannot buy SOL after the loss. The ETH peer
retains its original 10000 USD. Cobalt displays REPLAY, the pair's
9474.32 USD equity and zero quantities, the transition sequence, a locked
Tier 3 and a final 100% cash reserve. Removing the pair manifest and
retrying the final tick reproduces identical logical rows and Cobalt JSON.

## Evidence

```sh
go test -race -p 2 -count=1 -v ./internal/wiring/... ./test/shadow_e2e/... ./test/archcheck
```

The race-enabled proof, including setup and recovery, took 2.83040892 s
in the focused suite. The suite used disk GOTMPDIR for compiler scratch
and the existing system temporary directory for journals. A separate
diagnostic forcing TMPDIR onto disk exceeded the five-second deadline.
The test retains its five-second context and wall-clock assertion.
Architecture reported zero M1, M2, W and 17 findings, one existing L
finding and no new islands.

A separate local check ran the built `gelt-shadow-fleet -mode live-forward
-spine` command three times with explicit fixture manifests, tape and
private state. The initial peer, enrollment run and restart completed in
0.582 s combined. This measures one local fixture, excluding compilation.
No raw bars were committed. No accounts, credentials, service state,
orders, paid inference or live market inputs were used.
