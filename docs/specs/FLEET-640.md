---
ticket: FLEET-640
title: Offline Paper sleeve settlement on synthetic forward closes
base: ecd1d67083e996d6575ff1d726efe034851ea08e
scope: Tier 1 synthetic fixtures only
tier3_locked: true
activation: false
---

# Paper sleeve contract

The default forward spine stays shadow-only. The production command has
no responder. Supplying `-mode live-forward -spine -paper` with explicit
manifests stops before opening state. A later owner decision is required
for any provider integration, credentials, deployment or activation.

## Model and limits

- Only Go callers injecting an in-process `PaperFixture` can exercise the
  contract. There is no network client, configurable endpoint, redirect,
  order submission, account read or autonomous loop. The fixture joins
  [order identity](https://docs.alpaca.markets/us/reference/getorderbyclientorderid),
  [terminal status](https://docs.alpaca.markets/us/docs/orders-at-alpaca)
  and [crypto fee](https://docs.alpaca.markets/us/docs/crypto-trading-1)
  evidence in a synthetic settlement response. This is a test schema.
- Multiple strategies can share a pair. Each mock sleeve requires one
  USD pair. Promotion models a one-time purchase at the close using the
  lifecycle weight times a fixed $1,000 reference amount, rounded down
  to nine quantity places. HOLD never rebalances. This sizing fixture
  establishes no buying power, cash grant or broker execution price.
- Check the full locked batch before lookup. Reject live origins and
  destinations. Bind each intent to strategy, rule digest, receipt and
  side. Exact decimal accounting attributes net base units after buy fees
  and USD proceeds after sell fees. Aggregate inventory begins with
  0.000207247 BTC outside all sleeves. Settlement must match the original
  intent and synthetic account, including the resulting available units.
- Demotion halts entry immediately. Size the same-bar exit only from
  reconciled sleeve units. Unknown or nonterminal results retain the
  original identity. Reconcile a late buy before exiting. Terminal partial
  exits retain a flatten obligation for residual units. Dust below $10
  remains halted. A new promotion cannot bypass outstanding recovery.
- The local fixture GET has a 12-second budget, up to three attempts,
  deterministic jitter and injected waits. Respect numeric Retry-After
  on 429/503 and stop on unsupported values or budget exhaustion.
  Diagnostics contain fixed classes, status and attempt only.
- SQLite stores the modeled close with the receipt checkpoint. Restart
  replays accepted evidence without HTTP and verifies recomputed rows.
  Never mix mock and shadow histories. In `routes.json` the existing plan
  describes simulated decisions. Only `mock_paper` shows the separate
  synthetic settlement ledger, pending intents and obligations.

## Files and evidence

- `internal/router/{router,paper,paper_test}.go` define the optional
  projection, execution target and tests for sibling isolation, late
  fills, account mismatch, missing fees and Tier 3 rejection.
- `internal/wiring/{forward,paper,paper_test}.go` connect the closed-bar
  lifecycle, checkpoint replay and mock responses. Tests inject decay,
  full and unresolved sales, duplicate closes, retries and private markers.
- `cmd/gelt-shadow-fleet/{main,main_test}.go` reserve the flag and test
  rejection in a subprocess. This specification is `docs/specs/FLEET-640.md`.

Reproduce locally under the shared heavy-test lock with Go 1.26.12.

```sh
go test -race -p 2 ./internal/router/... ./internal/wiring/... ./cmd/gelt-shadow-fleet/... ./test/archcheck
go test -v -p 2 ./test/archcheck -run '^TestArchitecture$' -count=1
```

The draft PR records the frozen source, independent review and gate
results. No provider behavior, real fills or deployment readiness is proven.
