---
ticket: FLEET-690
base: b3b9cb928eb54f25085fb68e6bb8574dd22a40ac
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
---

# Batch 16 joint downside

## Frozen protocol

Only the Batch 11 private loader shared by Batches 14 and 15 may open
the three pinned Train+Val directories. It authenticates all headers,
cutoffs, provenance and file modes before loading the bounded payloads.
Use the common 921 UTC dates from 2023-03-05 through 2025-09-10 inclusive.
Earlier authenticated ETF closes supply warmup only. No alternate inputs,
holdout access, requests, orders, qualification or changes to the locked lead.

- Start flat with $225 in each sleeve and a separate $50 reserve. Cross
  Coinbase and Alpaca with Batch 10 phase-zero 55/20 and Batch 15
  crypto_55_20_volcap, costs 1×, 2×, 3× and zero or one extra session
  of delay in both markets. Compare each pair against the unchanged
  Batch 10 macro6_120 and Batch 14 macro6_lowvol_60 schedules. Both
  controls exclude SPY from selection. The new selector includes SPY.
- For each calendar month's first completed ETF session, decide for the
  next ETF open. At historical ETF open j pair the ETF simple close return
  from j−2 to j−1 with the crypto sleeve's one-day return ending on the
  UTC date immediately before j. Thus a Monday open pairs Friday's ETF
  close with Sunday's completed crypto day. Reconstruct after-fee daily
  closing equity from the matched frozen crypto positions and reconcile
  each opening equity exactly. Do not use the decision day's crypto close.
  Use the most recent 60 such pairs including the decision open's pair.
  Stay in cash until all pairs exist. Never substitute an earlier UTC day.
- Among GLD, QQQ, SMH, SPY, TLT and XLE with strictly positive return
  over 120 completed sessions, plus cash at zero ETF return, minimize the
  mean squared negative part of 0.45 times the sum of the two returns.
  Keep an eligible incumbent on ties, then cash, then lexical order.
  Delay the frozen target one ETF session in the lag case. No re-ranking
  during the delay. No same-name resize. Fail on any refused monthly
  target to prevent a daily retry. Liquidate at the final available open.
- Exact Fraction accounting. Each entry includes fees within its cap.
  ETF 5/5 bp, crypto 15/25 bp entry/exit before scaling. Respect $100/$150
  floors and $25/$50 deadbands. Full exits below $10 fail closed.
  Use Batch 9 combined daily opening marks with ETF carry across closures.
  Count continuous $425 and 15% peak drawdown episodes without interrupting
  the diagnostic path. Any trip rejects the selector. Also reject for
  drawdown at least 15% at 2× or +1 session, either sleeve unfunded, or
  more than five percentage points behind the matched lead without strictly
  lower maximum drawdown. Any rejected scenario falsifies the overall screen.
  Compare low volatility separately without adding another rejection rule.

## Files and reproduction

Run `python3 -m unittest research.campaigns.test_batch16_joint_downside_etf_trainval -v`.
The socket-disabled `python3 -m research.campaigns.batch16_joint_downside_etf_trainval`
emits the aggregate JSON. Render that object with the module's `markdown`
function. The two modules in `research/campaigns/`, this spec and
`docs/research/batch16-joint-downside-etf.{json,md}` are the entire change.

## Completion evidence

The rules were frozen at `e1a129e` before scoring. Six synthetic tests
passed, including the Friday/Sunday pairing for Monday's open, future
price perturbations, exact lookback, incumbent and cash ties, delayed
fills, fee conservation, breaker boundaries and strict five-point rule.
The CLI reproduced the [aggregate JSON](../research/batch16-joint-downside-etf.json)
byte for byte. SHA-256
`34ed780256722da97098f1910677aee7d1be42096c53230e40ed0c802e0ba8b1`.
The [full table](../research/batch16-joint-downside-etf.md) was rendered
from that object. Independently checked coverage, 72 account identities,
common crypto equity across each triple and 96 signed differences.

**Rejected on Train+Val.** All 24 scenarios funded three ETF entries
from 28 monthly decisions. No breaker tripped. The joint book trailed
the lead by 32.81–41.25 percentage points. In 14 cases, including all
four 2× cases with normal timing, it also failed to reduce drawdown.
The other ten had lower drawdown than the lead. Low volatility had
higher net return and lower maximum drawdown than joint in every case.
These descriptive observations leave the lead and all gates unchanged.
