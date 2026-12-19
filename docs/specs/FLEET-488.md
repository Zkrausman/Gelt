---
type: Specification
title: FLEET-488 BTC paper rollback evidence foundation
status: offline-candidate
execution_enabled: false
hosted_proof: unavailable
---

# One-intent rollback rehearsal

This is the offline portion of FLEET-488. Hosted proof remains **NOT
PROVED**. No argument selects a broker, credential, real account, price,
release or input file. With no arguments the command refuses. The only
accepted argument runs a disposable synthetic case from the repository root.

```sh
GOPROXY=off go run ./cmd/gelt-paper-rollback-fixture --synthetic
GOPROXY=off go test -race -p 2 -count=1 ./cmd/gelt-paper-rollback-fixture
```

## Synthetic contract

- `proof.go` binds one synthetic session and release to the exact origin
  `https://paper-api.alpaca.markets`, a single account, an owner approval
  digest and a distinct rollback identity. The fixture requires a complete,
  flat active USD baseline, no open orders, exclusive custody, independent
  rollback availability, trusted UTC and supervision at both admission
  checks. These are injected facts. The fixed interval is half-open and
  lasts 24 hours. The fixture permits only a BTC/USD GTC limit buy. The
  test price, 1.00 BTC quantity, 50-cent fee maximum and 10,050-cent
  full-fill reservation have no operational meaning.
- `journal.go` uses immediate SQLite transactions, one connection per
  session and full synchronization. One durable slot holds the manifest
  binding, stable 45-character client ID, payload digest, worst-case cash
  reservation and UTC admission time. A connection-local grant dies with
  the worker. A distinct commit consumes it and records the sole simulated
  dispatch before fake acceptance. Stop serializes against this commit.
  Expiry, clock reversal, supervision loss or invalid preflight blocks
  dispatch. A new reader fences the previous worker before recovery.
  A crash before reservation commit leaves no intent or dispatch.
  A committed reservation without acceptance remains unresolved.
  A transient miss never causes resubmission. No database transaction
  spans network I/O because this fixture has no network transport.
- `main.go` closes the synthetic runner before the owner session starts.
  The simulated cancel records only the known matching open order ID and
  a 204 acknowledgement. It cannot release funds. Reconciliation performs
  original-client-ID lookup and checks the full account open-order page
  chain, order binding, cumulative fills, distinct execution IDs, fees,
  cash and BTC position. A separate pure check can evaluate the same
  manifest and complete snapshot without the runner database. The emitted
  `OwnerEvidence` contains the synthetic manifest, targeted acknowledgement,
  terminal snapshot, execution details and both all-asset order pages.
  Verify the original client and broker IDs, empty order lists, distinct
  execution sum, fees and cash directly from this packet. Identical
  executions count once. Consistent older observations cannot replace
  later fills. Missing or contradictory evidence confers no release.
  A local stop, an expired session and a pending cancel leave GTC risk.
  No flatten or account-wide cancellation exists.
- The frozen example starts at 20,000 synthetic USD cents. After the 204
  it retains 0.40 BTC filled and 0.60 pending. A late 0.10 fill leaves
  0.50 pending. A complete terminal cancellation releases only the
  remaining 0.50. The owner still holds 0.50 BTC, with 14,995 cents cash
  and 5 cents of fees. The receipt uses hundredths of BTC and integer
  cents. Other precisions, fee assets and unrelated activity require
  separate reconciliation.

## Verification and outstanding authority

`rollback_test.go` covers preflight refusal, process death before and
after commit, lost acknowledgement, original ID recovery, stale worker
Stop, session expiry, incomplete pages, duplicate and reordered executions,
cash and fee mismatch, terminal zero-fill and full-fill cases. Local
ordinary and race tests passed with 58 named tests and subtests. Scoped
vet, lint and build passed. In an isolated network namespace the compiled
fixture returned 0 for the synthetic case and 1 without arguments or
with an unsupported argument. No network call was observed.

The options order adapter restricts orders to options. The observer is
GET-only. Neither changes here. The fake broker and runner have separate
tables in one trusted disposable store. Hashes detect inconsistent local
records but cannot authenticate external evidence or prevent wholesale
rollback. No signed operational authorization, hosted sender, independently
credentialed owner tool or broker receipt is supplied.

Before any separately approved paper action, review the actual BTC
adapter, account and release binding, supported precision, fee bounds,
trusted clock and durable custody. Independently prove the owner can
fence the runner, enumerate all account orders and reconcile complete
activity, cash, fees and positions. Require exact targeted cancellation
authority and persistent residual tracking before the one-intent attempt.
If unavailable, keep admission closed. No operational paper validation,
Stage 2, paid model or real-money action is authorized by this fixture.
