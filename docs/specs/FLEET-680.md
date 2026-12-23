---
ticket: FLEET-680
status: DRAFT
scope: offline replay and frozen qualification data
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Combined Barbell breaker

## Contract

The default [Batch 9 replay](FLEET-677.md) still counts breach episodes
and follows the counterfactual path. Only an explicit
`gelt-shadow-fleet -op replay-barbell500 -enforce-breaker -etf-tape <path> -crypto-tape <path> -out <path>`
opts into enforcement. Reject duplicate, false and cross-operation flags.
No external service, live inventory, orders, credential access, activation,
holdout runner or new data source is involved.

At each UTC date, the two simulated books first settle their eligible
opens and fees, carrying the last ETF mark over closures. Include $50
inert cash in each combined mark. Each 1×, 2× and 3× book pair independently
latches when equity is at most $425 or at most 85% of its running peak.
The mark is post-cost, so detection cannot cause a retroactive fill.
Once latched, both targets stay flat permanently. Each remaining position
exits at its own next eligible open. The full-gross $10 guard, one-session
minimum, exact cash and fee reconciliation and terminal liquidation still
apply. No resizing, cross-funding, price extrapolation or re-entry.

A halted run adds `halted: true` and, for actual forced exits, a
`flattened` symbol-to-UTC-date map. Omit these fields otherwise to keep
the audit and no-breach outputs byte-identical. Continue counting breach
episodes on actual post-liquidation marks. If the first crossing occurs
at the final mark, the original terminal sale already left both sleeves
flat. A penultimate breach uses the last open once. Reject an incomplete
or dusty unwind without publishing results.

## Changed files

- `internal/barbell500/replay.go` adds the mode, latch, dated liquidation
  evidence and terminal cash, units and position checks.
- `internal/barbell500/{breaker_test.go,parity_test.go}` cover inclusive
  boundaries, recovery, terminal sales, dust and existing audit invariants.
- `cmd/gelt-shadow-fleet/{operator.go,barbell500.go,barbell500_test.go}`
  implement the CLI opt-in and check actual output, fees and the frozen schema.
- `cmd/gelt-shadow-fleet/manifests/candidates/qualification/barbell500-225-225.json`
  records the qualification policy. Its entire schema and exact SHA-256
  `f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`
  are pinned in the command test. It supplies no runtime parameters.
- `docs/specs/FLEET-680.md` records the decision timing and evidence.

## Evidence

The synthetic CLI fixture buys GLD and BTC/USD at 100 on Monday May 1,
2023. Both mark at 70 on Friday May 5. BTC exits Saturday at 150, lifting
equity back above both thresholds. GLD still exits Monday at 140. All
cost tiers reconcile both entry and exit fees and the final cash including
reserve. Each sleeve has exactly two sides, zero dust and no subsequent
buy. Boundary cases test equity one millionth above, at and below $425
and $510 after a $600 peak. The $425 case also crosses the peak threshold
because the initial peak is at least $500. The $510 case is peak-only.

Compiled the pre-change binary from `92331ab5f13eee762d928a49a6570e63fd27f65c`
and compared complete reports and receipts against the new CLI, using
the frozen Python fixture and only the three read-only [FLEET-677](FLEET-677.md)
Train+Val mounts. The existing Python unittest passed all three tests,
including nine exact equity and drawdown comparisons with no skips.
Each row below covers all three fee tiers. Default reports matched the
base bytes. Neither real venue breached. Both modes matched exactly for
both venues using the pinned macro and pre20250911 crypto inputs only.

| Fixture | Base and default SHA-256 | Enforced SHA-256 |
| --- | --- | --- |
| Synthetic | 6a0011d8e5879756ea947784725ededf8f368bf9b57810a6aaee339950a5200b | 96b4353bab4075180dbeef71fe75214d553ed9c4ed10073fb0708f373c78139b |
| Coinbase | dc461bcfadcbe9010b6204f0a1548c075cc0407a50e7e274baebcced366401db | dc461bcfadcbe9010b6204f0a1548c075cc0407a50e7e274baebcced366401db |
| Alpaca | b9391b71a3df904c81b5a8f13f9b1fa9f3e6a93ce320155098b3fdc459334a17 | b9391b71a3df904c81b5a8f13f9b1fa9f3e6a93ce320155098b3fdc459334a17 |

The compiled weekend fixture produced SHA-256
`350446276ab03d3ee3b63c0ea81da1f704a42f531c877408d59ed2996b1a1ec9`.
Independent exact cash calculations matched all three tiers. Final dollars
truncated to six places were 700.837179, 699.178705 and 697.524558.
Build, vet, patch lint, architecture and focused breaker and schema race
tests passed. Zero layer inversions, unclassified packages or new islands.
Rule L retains the prior recorded finding in cmd/gelt-btc-paper.

## Candidate directory compatibility

A direct JSON child caused the existing Forward scan to quarantine the
batch at day 58 of TestDonchianCandidates. The approved qualification
subdirectory keeps the frozen file outside both non-recursive manifest
scans. The file bytes and SHA-256 are unchanged. Neither loader, strategy
discovery nor quarantine policy changed. The existing candidate test
exercises the two Donchian books through the CLI and checks both their
exact balances and locked routes.
