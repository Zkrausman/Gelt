---
ticket: FLEET-656
base: e81e154bff3c3304893c043c1a51ee8d9de637aa
scope: synthetic replay and modeled settlement only
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0.00"
activation: false
---

# Small-account synthetic policy

Use `cmd/gelt-lifecycle/capital.small500.json` as the complete v2 policy.
The optional profile requires replay, exact policy values and a locked
account. Legacy equal weight, inverse volatility and risk parity retain
their sizing and original $1,000 mock reference. The command never sends
orders. Only synthetic evidence changes the modeled balances.

## Selection and funding

Rank paper-stage sleeves by descending net expectancy at twice modeled
cost, including canonical fractional scores, then ascending strategy ID. A missing score ranks as zero and an
insufficient or frozen receipt cannot grant a fresh entry. One target gets
90% and two get 45% each. Snapshot weights describe desired blocks.
Only the modeled book records funds, pending identities and actual units.

Start with $500 of cash. The owner's 0.000207247 BTC is outside equity,
buying power and sleeve inventory. Protect $50 even after losses. Size
each selected block from the lower of marked equity and $500 less $50,
divided by the number selected. Round quantity down to nine places.
Require sufficient free cash for the entire block. Reserve its dollar
amount until matching terminal evidence. A fill exceeding the reservation
including USD fees cannot settle. Crypto buys pay modeled fees in base
units. ETF buys and all exits use USD fees. A count change can require
a full exit and later re-entry when a block exceeds its new cap. A smaller
surviving block stays intact. Never spend exit proceeds on the same
close. No fractional rebalancing for mark drift.

| Model | Minimum entry | Target change deadband | Minimum venue notional |
| --- | ---: | ---: | ---: |
| Crypto | $150 | $50 | $10 |
| ETF | $100 | $25 | $1 |

A required exit ignores the deadband. Dust stays halted with an exit
obligation until sellable. Pending intents retain their original identity
and prevent new grants. Late buys reconcile before any exit. At or below
$425 equity, latch the account for the rest of the replay, halt buys and
request full liquidation of each reconciled sleeve. No sale can consume a
sibling's units. Options are excluded. Below $2,500 the options constraint
also applies. At or above that threshold the Tier 3 lock still refuses live
allocation.

## Session model

The clock is the UTC close timestamp. The synthetic calendar counts Monday
through Friday, with weekends mapped to Friday for aging. No holiday,
exchange hours, broker classification or regulatory compliance is inferred.
The model opens ETF positions only on weekdays, with one active sleeve per
ETF. Routine exits wait for a later weekday session. FAST_BREAK, safety
requests, hard breaches and account liquidation override the hold.

A late ETF entry uses its reconciliation session. An emergency sale uses
the session of its original intent. Count a same-session sale once on its
first positive terminal fill. Outstanding exits block entries. Reserve
emergency capacity for open same-session ETF entries. Two emergency
round trips in the current and previous four sessions latch
`CASH_ONLY_PDT_GUARD` for ETF entry until capacity ages out.
Emergency exits remain enabled. Crypto has no overnight restriction.

## Replay and restart

Run `gelt-lifecycle -policy cmd/gelt-lifecycle/capital.small500.json
-fleet FLEET -evidence EVIDENCE -as-of CLOCK -route-plan -positions TAPE`.
With prior lifecycle receipts also supply `-state DIR`. A preview writes
no state. The external synthetic tape must include each synchronized close
from genesis, including the current close. A one-sleeve first frame looks
like this.

```json
{"calendar":"synthetic-utc-weekdays-v1","closes":[
  {"at":"2026-01-07T00:00:00Z","marks":{"alpha":{"Symbol":"BTC/USD","Price":"450000"}},"fills":{}}
]}
```

Each sleeve has one modeled leg. Crypto symbols use BTC, ETH, SOL, LINK,
LTC or AVAX with /USD. ETF fixtures use SPY, QQQ, VTI, IWM or TLT with
/ETF. Marks must match the fleet leg and remain consistent across siblings.
The fills map keys terminal synthetic PaperFill evidence by client ID.
An empty map supplies no settlement. Keep the emitted close_sha256 with
each committed frame. For multiple observations at one timestamp, set
through_seq to the last lifecycle receipt sequence of each frame to
disambiguate the boundary. Same-bar safety receipts can change one
sleeve alone. Unchanged siblings retain their last verified stage and
score without receiving new entry permission. Replay verifies the digest chain and derives the
book, reserves, halt and rolling window from scratch. Missing frames,
mismatched digests, unbound fills and legacy inventory are refused. The
tape and saved digests are trusted local fixtures, without external
authentication. All route-plan sleeves stay shadow-only.

## Files and checks

- cmd/gelt-lifecycle/{capital.small500.json,main.go,main_test.go} provide
  the profile, CLI help and simulated route test.
- internal/lifecycle/{capital,input,allocate,decision,run,small500_test}.go
  define and verify the profile, ranking and replay bindings.
- internal/router/{router,paper,small500,capital_plan,small500_test}.go
  implement and test modeled cash, settlement and recovery.
- docs/specs/FLEET-656.md records scope, assumptions and evidence.

Focused synthetic sequences ran under two seconds. Tests include exact
ties, sub-cent boundaries around the halt, fee and reservation mismatches,
late fills, sibling isolation, full rotation, ETF hold and emergency exits,
weekends, replay tampering and refusal without a book. The scoped race
suite passed. Architecture reported M1=0, M2=0, W=0 and 17=0.
No real fills, prices, account data, live calendar, provider behavior,
service state or deployment were tested.
