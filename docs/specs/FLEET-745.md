---
ticket: FLEET-745
title: Macro-6 absolute trend gate
base: 3b15b1aba7e88d8f7b7ee73baff36c291d41c6dc
scope: Offline Train+Val
risk: high
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Rule and integration

At ETF open i, `internal/barbell500/trend200.go` takes the existing
`lowVolWinner` and requires 200 completed ETF sessions. Stay in cash if
the winner is absent or 200 times its last close is at most the sum of
closes in [i−200, i). No fallback. All arithmetic uses `money.Decimal`.
Fixed uses the existing books and combined breaker. Bounded InvVol uses
the same gated plan for trading and control marks. Both keep VolCap,
$100 ETF and $150 crypto entry floors, deadbands, $50 reserve, $425
hard floor and 15% peak drawdown latch. Owner BTC remains separate.

`internal/barbell500/manifest_eval.go` registers only the two new
`macro6_trend200` / `volcap_55_20` combinations. Run
`testdata/barbell_manifests/barbell500-volcap-trend200-{fixed,invvol}.json`
individually through the compiled `gelt-qualify -barbell-manifest` mode.
No Python runner changes, activation or broker access.

## Evidence

- `trend200_test.go` and `manifest_eval_test.go` cover warmup, an exact
  equality and adjacent decimal values, rank veto, lagged exit/re-entry,
  both breakers and exact direct/manifest parity (0.000000 difference).
  The focused Go tests passed in 2.763 s. The race suite passed for
  `internal/barbell500`, `cmd/gelt-qualify` and `test/archcheck`.
- [Batch 27](../research/batch27-trend200-manifest.md) and its
  [JSON receipts](../research/batch27-trend200-manifest.json) cover
  2023-03-05 through 2025-09-10 UTC. Eight EVALUATED reports, 12 exact
  matched ties and zero trips. The [ledger](../research/HYPOTHESIS_LEDGER.md)
  rejects the improvement hypothesis. All 30 intake and Batch 18
  synthetic Python tests passed.
