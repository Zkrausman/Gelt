---
ticket: FLEET-691
base: 0fe4742d594c5f230d4724b3f95241d2ca14fb87
scope: Train+Val
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Batch 17 · Decorrelation and volatility-capped barbells

## Experiment

Use only Batch 15's private, pinned Batch 11 loader for both 921-day
BTC/USD and ETH/USD panels and the six ETFs. The common clock starts
2023-03-05 and ends before 2025-09-11 UTC. Earlier ETF sessions supply
warmup. No Holdout access, external requests, orders, spending or activation.

- Anchor on Friday 2023-03-10. Evaluate alternate Fridays after UTC close,
  skipping any 27th scheduled decision in a trailing 365-day window.
  The 64 dates include warmup. Use the last 26 common SPY session dates
  through Friday, including Friday when traded. Take simple close returns
  between consecutive matched dates for both markets, spanning weekends
  and holidays. This matches daily dates, not intraday closing instants.
- Compare Pearson correlations on returns 6–25 and 1–20. Omit a symbol
  with undefined correlation in either window. Choose the lowest change
  strictly below −0.10, then lexical order. Otherwise hold cash. Signed
  squared correlations and sign-aware squaring preserve exact Fraction
  comparisons, including equalities involving irrational roots.
- Use identical timing and warmup for strongest positive 20-session
  momentum. Also compare the original daily Batch 10 55/20 and Batch 15
  55/20 with a strict 4% population standard deviation entry ceiling over
  20 daily returns. Reconcile the uncapped path to Batch 10 at each open.
- Fill at the next UTC open or one open later. Charge 15/25 bp crypto
  and 5/5 bp ETF entry/exit scaled by 1×, 2× and 3×. Keep $225 per sleeve
  including fees, $150/$100 minimum notionals and $50/$25 deadbands.
  Hold unchanged names without resizing. Sell before rotating, reject
  invalid prices and liquidate on the last open. For the two new synthetic
  rules, record positive exits below $10 as hypothetical liquidations and
  fail the screen for any such exit. Frozen controls retain their original
  dust guards. No pinned path had dust. Mean trip bp use each
  actual fee-inclusive entry and net exit. A refusal count of null means
  Batch 15 does not expose it.
- Audit crypto with the inactive $225 and $50 reserve in cash. Separately
  pair the capped sleeve with Batch 10 phase-zero macro6_120 and Batch 14
  macro6_lowvol_60, carrying ETF marks across closures and delaying ETF
  fills by one tradable session in the lag case. Batch 9 counts continuous
  episodes at or below $425 or at least 15% below peak on opening marks.
  Keep scoring the diagnostic path after breaches. A single episode fails
  the zero-breach screen. Require at least 150 mean net bp per trip in
  every 2× crypto case. Screens confer no qualification.

## Completion and reproduction

The scoring protocol was frozen at 6a3d8b4. Decorrelation failed with
20 Coinbase and 18 Alpaca trips at 2×, below momentum and both daily
controls in all four comparisons. Only Coinbase without extra delay
cleared 150 bp. All four breached peak limits. Neither barbell breached
either limit across 24 paths. At 2× the low-volatility ETF reduced both
drawdown and return in all four comparisons. Reuse of Train+Val and small
trip counts limit inference.

Changed files include this specification, the two modules below and
[Markdown](../research/batch17-decorrelation-volcap-bench.md) and
[JSON](../research/batch17-decorrelation-volcap-bench.json) reports.

```bash
python3 -m unittest research.campaigns.test_batch17_decorrelation_volcap_trainval -v
python3 -m research.campaigns.batch17_decorrelation_volcap_trainval
```

Seven synthetic tests passed, including a 99% terminal price drop. The socket-disabled module reproduced the
JSON byte for byte (SHA-256
`64de1d7730dcfcbe3a469747483b36629915a6e4eec7f821581e61cf77b854b6`).
Calling the module's `markdown` on that decoded JSON reproduced the
Markdown byte for byte. The CLI accepts no overrides.
