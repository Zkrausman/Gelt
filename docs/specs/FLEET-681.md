---
ticket: FLEET-681
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: 6af693e0f8d3aa46fe4aa99f8de68e8bdf99d18d
tier3_locked: true
---

# Batch 13 pullback ETF robustness

Freeze before scoring. Only this spec and
`research/campaigns/batch13_pullback_etf_robustness.py` and
`research/campaigns/test_batch13_pullback_etf_robustness.py` change.
No selection, tuning, holdout, overlapping caches, spending, execution
service, promotion or change to the locked lead.

Use the unchanged Batch 11 cutoff-safe loader and its independent pins,
inventory, modes, provenance, digest, finite OHLC and timestamp checks.
Macro-6 has 1,288 sessions from 2020-07-27 through 2025-09-10.
Use daily UTC open marks, carry through closures, start flat, keep $50
inert and exclude owner BTC. Standalone cap $450. Fees inside each cap.
All calculations use Fraction. Truncate displays toward zero to six decimals.

## Frozen protocol

- Batch 12 pullback_etf without changes. SPY strictly above SMA200,
  weakest non-SPY 10-session return <= -3%, lexical ties. Exit at
  close >= SMA10 or 20 sessions held. Minimum one session, no same-open
  reentry. ETF fees 5/5 bp at 1/2/3×, floor $100, deadband $25. Full
  exits override bands. Reject gross exits below $10. Flatten at final open.
- Compare normal next-open fills with one additional ETF session of
  delay on both entries and exits. At session i use the decision for
  i-lag with closes strictly before i-lag and entry index shifted back
  by the same lag. No pre-window pending orders. Final liquidation overrides
  delay. Compare unlagged standalone marks, sides and fees with Batch 12.
- Full history includes cash warmup. First eligible opens after 200
  closes are 2021-05-12 and the next session respectively. Last open
  is liquidation only. Report annual returns linked from previous year-end
  equity, intra-year maximum drawdown from that starting mark, eligible
  sessions and sides. Never reset the book. Attribute Batch 9 $425 and
  15% peak episode entries by date using continuous portfolio history.
- Separately restart flat on the 921 UTC dates [2023-03-05, 2025-09-11)
  with prior ETF closes for signals only. Compare both standalone lags
  against each unchanged same-cost Batch 9 225/225 + $50 lead using
  Batch 11 exact daily and running drawdown Pearson correlations.
- Only the fixed 125/100/225 + $50 diagnostic on this common window,
  normal timing at each stress, both venues. Reuse Batch 9 120-session
  ETF and 55/20 crypto simulations, including crypto 15/25 bp costs and
  $150 floor. Record actual sides, pullback refusals, net and maximum
  DD deltas in percentage points against the lead. The $100 sleeve has
  less than $100 available after fees. Count each eligible flat entry
  rejected by the sizing rule. Leave blocked capital idle. No top-ups.

## Verification

Protocol frozen at `da49788`. Six tests passed with
`python3 -m unittest research/campaigns/test_batch13_pullback_etf_robustness.py`.
The socket-disabled CLI `python3 -m research.campaigns.batch13_pullback_etf_robustness`
exited 0 under the shared lock. Aggregate JSON (2,930,445 bytes) SHA-256
`0168f2f7f588535d62b4d38ec42f5e456027bfd07ccf4e376378ebdcd540e271`.
All unlagged standalone paths matched frozen Batch 12 marks, fees and
side counts. Common-window unlagged exact summaries and correlations
and all six lead audits matched saved Batch 12 evidence. Verified annual
return linkage, side counts, episode counts, 24 correlation displays and
diagnostic deltas from JSON. No raw bars in Git.

## Full standalone window

1,872 UTC marks from July 27, 2020 through September 10, 2025. Lag counts
extra ETF sessions. H/P are entries into $425 and 15% peak-loss episodes.
All standalone paths had zero refusals and zero stranded exits.

| Cost × | Lag | Eligible opens | Net % | Max DD % | 30d DD % | 60d DD % | Sides | H/P | Peak entry dates |
|---|---:|---:|---:|---:|---:|---:|---:|---|---|
|1|0|1087|47.485280|11.841028|9.412312|9.412312|154|0/0|—|
|1|1|1086|40.103586|14.969121|9.963048|12.056793|154|0/0|—|
|2|0|1087|40.506661|12.404492|9.589443|9.589443|154|0/0|—|
|2|1|1086|33.068374|15.794635|10.420944|12.415236|154|0/2|2022-12-12, 2022-12-16|
|3|0|1087|33.535558|12.979074|10.034219|10.034219|154|0/0|—|
|3|1|1086|26.004272|16.598338|10.935359|12.780896|154|0/3|2022-12-09, 2022-12-15, 2022-12-20|

### Annual attribution

2020 is cash warmup only. First eligible opens were May 12 and May 13,
2021 for normal and delayed execution. All 251 sessions in 2022 were
eligible. 2025 ends September 10. Annual DD restarts at prior year-end
equity. Continuous drawdown can breach 15% from a prior year's peak
even when annual DD is smaller. Returns below are percentages.

| Year | Lag | Eligible | Sides | 1× net | 1× DD | 2× net | 2× DD | 3× net | 3× DD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|2020|0|0|0|0.000000|0.000000|0.000000|0.000000|0.000000|0.000000|
|2020|1|0|0|0.000000|0.000000|0.000000|0.000000|0.000000|0.000000|
|2021|0|163|26|21.039534|9.412312|19.844472|9.428031|18.651151|9.443802|
|2021|1|162|26|5.272933|9.107758|4.095064|9.122995|2.913354|9.138282|
|2022|0|251|14|-8.416229|11.841028|-9.017077|12.404492|-9.629365|12.979074|
|2022|1|251|14|-7.696855|11.506945|-8.330500|12.075592|-8.947577|12.620603|
|2023|0|250|42|20.653348|3.958768|19.243591|4.097629|17.787507|4.376692|
|2023|1|250|42|26.850868|4.978840|25.211690|5.186071|23.439538|5.405943|
|2024|0|252|46|0.693672|9.183558|-0.878417|9.589443|-2.541558|10.034219|
|2024|1|252|45|4.783803|12.402960|3.233433|13.436746|1.583956|14.543255|
|2025|0|171|26|9.511909|7.887253|9.022401|8.239311|8.487310|8.624230|
|2025|1|171|27|8.474692|8.235694|7.883394|8.713029|7.236496|9.251788|

## Common window standalone

March 5, 2023 through September 10, 2025. Correlations use daily returns
and continuous drawdown against the same-cost locked lead. CB means
Coinbase and AP means Alpaca. All correlation displays truncate exact
signed radicals stored as numerator_hex / sqrt(radicand_hex).

| Cost × | Lag | Net % | Max DD % | Sides | H/P | CB daily | CB DD | AP daily | AP DD |
|---|---:|---:|---:|---:|---|---:|---:|---:|---:|
|1|0|32.231119|10.283718|108|0/0|0.158407|0.295016|0.155954|0.218354|
|1|1|39.917728|12.420706|108|0/0|0.173204|0.142538|0.170322|0.081763|
|2|0|27.341331|10.601876|108|0/0|0.156152|0.309414|0.153791|0.223806|
|2|1|35.020257|13.231743|108|0/0|0.173525|0.167341|0.170773|0.098423|
|3|0|22.456424|10.944856|108|0/0|0.153783|0.287231|0.151513|0.184253|
|3|1|30.127675|14.067217|108|0/0|0.173747|0.226234|0.171132|0.150418|

## Fixed common-window diagnostic

The $100 cap failed the $100 entry floor on all 254 attempts at every
cost. The exact available notionals in dollars were 200000/2001,
100000/1001 and 200000/2003 respectively. Refusals are repeated flat-book
attempts, not independent trades. The $100 stayed idle alongside the $50
reserve. This compares reduced ETF exposure with the lead and cannot
measure a funded third sleeve. Side counts follow the allocation order.
Deltas are diagnostic minus lead in percentage points before truncation.

| Venue | Cost × | Lead sides | 125/100/225 sides | Lead net % | Diagnostic net % | Δ net | Lead DD % | Diagnostic DD % | Δ DD | Lead H/P | Diagnostic H/P |
|---|---:|---|---|---:|---:|---:|---:|---:|---:|---|---|
|alpaca|1|38/18|38/0/18|107.043205|89.300871|-17.742334|10.487593|7.696166|-2.791427|0/0|0/0|
|coinbase|1|38/20|38/0/20|102.878394|85.136060|-17.742334|10.483677|7.694379|-2.789298|0/0|0/0|
|alpaca|2|38/18|38/0/18|104.182353|86.837563|-17.344790|10.596408|7.992511|-2.603897|0/0|0/0|
|coinbase|2|38/20|38/0/20|99.854304|82.509514|-17.344790|10.592434|7.990764|-2.601670|0/0|0/0|
|alpaca|3|38/18|38/0/18|101.330334|84.382691|-16.947643|10.706643|8.294410|-2.412233|0/0|0/0|
|coinbase|3|38/20|38/0/20|96.839535|79.891892|-16.947643|10.702610|8.293563|-2.409046|0/0|0/0|

## Input receipts

| Directory | Object | SHA-256 |
|---|---|---|
|`trainval-alpaca-1d-pre20250911`|manifest|`af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07`|
|`trainval-alpaca-1d-pre20250911`|BTC/USD|`95eae46296d94f13b502e3a7f0683f721620631582bba431aae44c74f5b8f9d8`|
|`trainval-alpaca-1d-pre20250911`|ETH/USD|`b75d587e3216ae5d890131bff4b8322424271389efb9c21df13a65748407e085`|
|`trainval-coinbase-1d-pre20250911`|manifest|`ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733`|
|`trainval-coinbase-1d-pre20250911`|BTC/USD|`57ccef409a64235891e052459dbe2a8d82ab263555d9671b78d44fb3ff7f7a6a`|
|`trainval-coinbase-1d-pre20250911`|ETH/USD|`f3dd92cc859d4008c97677435c5578faeeaef6055b48781a026c225797e3992a`|
|`trainval-macro-etf-6-1d`|manifest|`165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf`|
