---
title: "FLEET-729 — Exact drawdown episodes and Batch 25 bond/equity cross"
base: 6ed49bfb256bc75d153874744c0e2ebd46917f01
pillar: A
risk: routine
scope: offline Macro-6 Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
holdout_accessed: false
---

## Decision

Reject the proposed cross-only adaptation. The study described in the
09:00 digest also requires own-momentum confirmation. We did not impose
that extra condition or tune the rule. The 2022-05-31 signal entered TLT
with a trailing return of −1621/11358. It filled June 1 or June 2 with
delay. This was one distinct declining-bond signal across the fee grid.

The candidate completed five trades against a minimum of twelve. It
earned less with lower account drawdown than both controls across all
twelve full-window cases. During 2022 it lost less than own momentum
while low-vol gained. See the [comparison tables](../research/batch25-bond-equity-cross252.md)
and [derived receipts](../research/batch25-bond-equity-cross252.json).

## Frozen protocol

Use only `~/.local/share/gelt-datalake/trainval-macro-etf-6-1d` with the
Batch 8 manifest pin `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf`
and calendar pin `e23a50e1dacba71c99d59689fa6a3b4a2072da4dc29ab6d1eddeba37f3a15bbd`.
The 1,288 sessions span 2020-07-27 through 2025-09-10, strictly before
2025-09-11 UTC. No combined preflight, crypto catalog, Holdout, provider,
order, service or runtime access. Keep the 0.000207247 BTC floor separate.

- Start all books flat at the first month-end with 253 closes, 2021-07-30.
  Score QQQ by TLT's 252-session return and TLT by negative SPY return.
  Buy the highest positive score, breaking ties alphabetically. Otherwise
  hold cash. Compare against monthly QQQ/TLT own returns and the native
  daily Batch 14 low-vol rule. Fill next open or one traded session later.
- Charge each side 5, 10 or 15 bp multiplied by 1, 2 or 3. Map all 18
  combinations including lag to 12 unique paths per rule. At 2× this
  gives 10, 20 and 30 bp. Use exact fractions through every comparison.
- Fund $225 with a $100 entry floor. Keep $225 idle and $50 in reserve.
  Count completed positions including final settlement, excluding that
  forced settlement from the twelve scheduled switches per calendar year.
  Carry prior holdings into the separate 2022 measurement and reset its
  peak at the 2021-12-31 mark. End on the last 2022 session, December 30.
- Reject for a $425 account trip, 15% or greater account drawdown or
  stranded dust in either window. Require twelve completed full-window
  trades, the switch limit, positive delayed 2× net and strictly greater
  net with no worse drawdown against each full-window control. Account
  peak and hard-floor trips are independent of the descriptive receipts.

## Files and evidence

- `research/stats/{drawdown_episodes,test_drawdown_episodes}.py` implement
  and test chronological peak, trough and recovery indices. The exact
  500→450→475→500→490→460 fixture closes a 10% episode and leaves 8%
  open. Appending marks preserves every closed episode.
- `research/campaigns/{batch25_bond_equity_cross252_trainval,test_batch25_bond_equity_cross252_trainval}.py`
  implement the campaign and test signals, accounting, gates and receipts.
- `research/agent_discover/{intake_cards,test_intake_cards}.py` register
  the tested rules and check duplicate screening. The two linked reports,
  `docs/research/HYPOTHESIS_LEDGER.md` and this spec record the decision.

From the checkout root, the following passed locally.

```sh
python3 -m unittest research/stats/test_drawdown_episodes.py research/campaigns/test_batch25_bond_equity_cross252_trainval.py research/agent_discover/test_intake_cards.py
python3 -m research.campaigns.batch25_bond_equity_cross252_trainval
```

The 30 requested tests took 0.089 s. The pinned run took 2.023 s and a
2.235 s repeat produced identical bytes. JSON SHA-256 is
`85cf3cfd186595be404d4047adb7defc0caf54f5ac026c72d1a6dfb0d0878b73`.
An independent calculation reproduced the 24 monthly paths' net, fees,
trade counts and maximum drawdown. Batch 14 matched the six overlapping
low-vol cases on traded-open marks, changes and fees using the same start.
An additional regression run passed 88 tests. The serialized Go test,
race, build, vet and new-issue lint checks passed. Offline govulncheck
found no vulnerabilities using the 2026-12-11 snapshot.
