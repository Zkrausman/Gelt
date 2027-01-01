---
ticket: FLEET-946
issue: 898
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Offline asset eligibility

Pass a synthetic `catalog.EligibilityQuery` to `wiring.CatalogGate`.
The result contains a typed code, asset class, session, minimum notional
and a Tier 3 lock that stays true on every path. The helper reads no
market data, changes no strategy definitions and never submits orders.

Supply exact `money.Decimal` values. Keep the owner's segregated BTC
separate from strategy funds. Every query requires `Tier3Locked` and at
least 0.000207247 owner BTC. No part of that balance can make up a
notional or capital shortfall. The gate checks the supplied balance
only. It neither sizes sales nor certifies available inventory.

| Query | Inputs | Offline result |
| --- | --- | --- |
| `AssetEquity` | XLB, XLC, XLE, XLF, XLI, XLK, XLP, XLRE, XLU, XLV, XLY, GLD, IEF, TLT, QQQ, SMH, SPY, BIL or SGOV | NYSE, fractional minimum $1.00 |
| `AssetCrypto` | BTC/USD or ETH/USD | 24/7, minimum $10.00 |
| `AssetOptions` | Empty symbol, zero notional, account equity in USD | Below $2,500.00 returns `options_capital_short`. At or above it returns `options_capital_met`. |

Spot symbols must match exactly and agree with the declared class.
`spot_eligible_offline` means the notional meets the minimum. Sessions
are labels only. Options queries evaluate capital alone and refuse
contract or order inputs. Neither positive code grants trading authority.

## Files and evidence

- `internal/catalog/asset_eligibility.go` implements the policy.
  `internal/catalog/asset_eligibility_test.go` checks every symbol,
  session and exact threshold, invalid decimals and class mismatches.
- `internal/wiring/catalog_gate.go` exposes the read-only check.
  `internal/wiring/catalog_gate_test.go` checks stable refusal codes,
  including bare BTC, a custody shortfall smaller than a satoshi,
  an unlocked input above the capital threshold and excess owner BTC
  alongside insufficient strategy funds.
- `docs/specs/FLEET-946.md` records the input contract and verification.

Run `go test -p 2 ./internal/catalog ./internal/wiring` and repeat with
`-race`. Check the committed patch with
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
