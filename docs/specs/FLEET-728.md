---
ticket: FLEET-728
title: "Batch 24 — Sleeve drawdown throttle"
base: 2b6aead4fd3b21ab1c1d1327af3a453ad88b7bbe
pillar: A
risk: routine
scope: Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Protocol

Compare a sleeve’s own realized and marked losses with its running
equity peak. On reaching 640, 720, 800, 880 or 960 basis points of
drawdown, limit **new entries only** to half of $225 until the sleeve
recovers or spends 20 consecutive sessions flat. The center is 800 bp.
Keep the paired fixed control and report every setting. No parameter
selection, reallocation, qualification or activation.

- Start each sleeve at $225. Reserve $50 separately in the combined
  book and $275 in the standalone book. Carry idle cash within each
  sleeve. Prices, thresholds, costs and comparisons use exact fractions.
  Only published percentages and fees truncate to six places.
- Preserve the Batch 22/23 signals, 25/5 bp crypto/ETF taker costs each
  way at 1×, 2× and 3×, next-open fills and one-extra-traded-session
  delay. The signal is delayed. Apply the capital guard at execution.
  Mark the incoming holding or realize the normal exit including fees
  before sizing a replacement. Count the new entry fee immediately.
- Retain $150/$100 gross buy floors and $50/$25 deadbands. A throttled
  ETF purchase fits the $112.50 fee-inclusive budget. An unaffordable
  crypto breakout leaves the book flat. A later trade requires a fresh
  signal. Neither a trigger nor a release resizes an existing position.
- A flat interval starts at exit and completes at the next traded open.
  ETF holidays and weekends do not advance the ETF clock. Recovery
  includes equality. Timeout resets the episode peak to current equity
  so the same realized loss cannot relock cash immediately. Signals,
  peaks and clocks are independent across sleeves.
- Preserve the control’s final common-open liquidation for settlement.
  Audit H/P episodes without interrupting the path. Also compute the
  first permanent halt at equity ≤ $425 or loss ≥ 15% from the account
  peak. Use the incoming position and sale fee at each next tradable
  open, with no re-entry. A missing next open leaves cash unreported.
- Evaluate 921 daily marks from 2023-03-05 through 2025-09-10 UTC.
  For standalone 2022 carry ETF history through both calendar year-end
  marks, measuring the account peak locally. Use all 737 common and
  182 standalone overlapping six-month windows. Reset the account peak
  within each slice and retain the path’s actual positions and equity.

## Implementation and source boundary

- `research/campaigns/batch24_dd_throttle_trainval.py` implements the
  guard, replay, diagnostics and offline module entry point. It verifies
  each unthrottled mark independently against the Batch 20 replay.
- `research/campaigns/test_batch24_dd_throttle_trainval.py` covers exact
  thresholds, held quantities, recovery and expiry, delayed signals,
  control parity, floor refusal, distinct breaker opens and cutoff refusal.
- `research/agent_discover/intake_cards.py` and `test_intake_cards.py`
  register tested economic signatures and check aliases in both features
  and requirements while retaining unrelated missing primitives.
- `docs/research/batch24-dd-throttle.json` contains derived metrics and
  pins. [The paired report](../research/batch24-dd-throttle.md) explains
  the evidence. [The ledger](../research/HYPOTHESIS_LEDGER.md) records
  the result. This document is the completion record.

The existing Batch 11 loader authenticates only the three private
directories under `/home/zack/.local/share/gelt-datalake` named
`trainval-coinbase-1d-pre20250911`, `trainval-alpaca-1d-pre20250911`
and `trainval-macro-etf-6-1d`. It checks Batch 7 source provenance,
Batch 8 macro identity and exclusive end bounds. The campaign checks
the session digest and full panel alignment. No overlapping catalog,
Holdout, provider, account, order or credentials are needed. The frozen
`f8dc7ebc` qualification failure remains unchanged.

## Completion and verification

All 12 combined controls and six standalone controls reconciled to
Batches 23 and 22. At 8%, combined net fell in 11/12 cases. DD improved
only at zero extra lag. Standalone 2022 net fell in all six cases without
a DD improvement. No H/P breaches occurred. Only synthetic evidence
exercised the first stop. No future or intraday result was established.

From the checkout root, the following focused and regression runs passed
28 and 54 tests respectively, including shared intake checks.

```sh
python3 -m unittest research/campaigns/test_batch24_dd_throttle_trainval.py research/agent_discover/test_intake_cards.py
python3 -m unittest research.agent_discover.test_intake_cards research.campaigns.test_batch18_volcap_lowvol_plateau_trainval research.campaigns.test_batch22_chandelier_hysteresis_trainval research.campaigns.test_batch23_btcgate_invvol_trainval research.agent_discover.test_digest_pipeline -v
python3 -m research.campaigns.batch24_dd_throttle_trainval
```

Two independent module runs on Linux with Python 3.14.4 matched the
published JSON byte for byte after integrating FLEET-724. SHA-256
`f63d1935a110d283dcf08c8d1c6983a6f9759a3180ed607c25fbbe8a1620ea7a`.
