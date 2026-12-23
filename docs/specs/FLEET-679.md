---
ticket: FLEET-679
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: 784afa125aeccc0d236cb6426f0b637bf11b43c6
tier3_locked: true
---

# Batch 12 non-momentum bench

Freeze before scoring. No optimization, qualification, trading inference,
paid calls, activation or holdout access. Only this file and
`research/campaigns/batch12_nonmomentum_bench_trainval.py` and
`research/campaigns/test_batch12_nonmomentum_bench_trainval.py` change.

Use unchanged Batch 11 inputs() with its exact manifest and payload pins,
metadata, private modes, finite OHLC, provenance and cutoff checks. Only
trainval-macro-etf-6-1d and trainval-{coinbase,alpaca}-1d-pre20250911.
Never inspect original overlapping or sealed directories. Score 921 UTC
open marks [2023-03-05, 2025-09-11). Prior ETF sessions warm signals only.

## Frozen decisions

Evaluate daily on completed instrument sessions, including the last close
in each SMA. Execute at the next open, break ties lexically and hold one
asset per sleeve. No same-open reentry after a dip exit. No resizing.

- pullback_etf enters only with SPY strictly above SMA200. Rank QQQ, SMH,
  GLD, TLT and XLE by lowest close-to-close 10-session return <= -3%.
  Exit after at least one session on close >= SMA10 or 20 sessions held.
- safe_haven_tlt_gld stays flat at SPY >= SMA100. Otherwise hold the
  strongest positive 60-session return among GLD and TLT, switching at
  the same open if needed. Cash if both are nonpositive.
- crypto_dip_mr ranks BTC/USD and ETH/USD individually above SMA200 by
  deepest close decline >=12% from the highest high of the last 20
  completed days. Exit on close >= SMA20 or a resting 12% stop from
  entry open. A breached opening gap fills at that open. An intraday
  low touching the stop fills at the stop, including on entry day.
  Reflect intraday proceeds at the following mark, record the actual
  exit day and skip the following open for reentry. Stop fills are a
  daily OHLC assumption, not guaranteed prices.

## Accounting and diagnostics

- Use Fraction arithmetic. Standalone $450 cap plus $50 inert cash,
  owner 0.000207247 BTC excluded. ETF 5/5 and crypto 15/25 bp entry/exit
  times 1/2/3. Batch 7 inside-cap buys with $100/$150 floors and $25/$50
  bands. Full exits override bands. Reject gross exits below $10.
  Liquidate at final open. Carry ETF marks across closures.
- Batch 9 open-mark audit counts transitions into <=$425 and >=15%
  peak loss, continuing the descriptive path. Report sides, completed
  trips, crypto annualized and rolling 365-day counts <=25, mean net
  bp/trip on fee-inclusive spend >=150 at 2× and Batch 9 concordance.
- Compare to frozen Batch 9 225/225 + $50 at matching cost and venue,
  both leads for ETFs. Batch 11 exact Pearson on daily simple returns
  and running percentage losses. Decode numerator_hex / sqrt(radicand_hex)
  as signed hexadecimal integers. Flat series undefined. Display truncates
  to six decimals. Strict DD flag uses integer comparison.
- For each venue with positive standalone net and DD correlation <0.45
  at 2×, replay only that diagnostic at 2×. Allocate $150 each to lead
  ETF, lead crypto and candidate, plus $50 inert. No cross-funding or
  scaling of prior results. Crypto stays cash because fees leave less
  than its $150 floor. Report actual sides, return and maximum DD with
  blend minus lead percentage-point deltas. No alternative sizing.

## Verification

Frozen at `253f9ba`. Seven tests passed with
`python3 -m unittest research/campaigns/test_batch12_nonmomentum_bench_trainval.py`.
The socket-disabled `python3 -m research.campaigns.batch12_nonmomentum_bench_trainval`
ran under the shared lock and exited 0. Aggregate JSON (4,029,182 bytes)
SHA-256 `22eae85d1e752c9b52c1a6fee7034ac959b2f146413433c1d076e53e17e2d0fb`.
Input receipts and all six lead percent summaries matched the cutoff-safe
Batch 11 output. Independently checked all 36 radical displays, 18 flags,
blend inclusion and exact deltas from JSON. No raw data committed.

| Manifest | SHA-256 |
|---|---|
| Macro | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` |
| Coinbase | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` |
| Alpaca | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` |

Both ETFs triggered the diagnostic on both venues. Both crypto paths
missed the 150 bp threshold and had negative 2× returns. Alpaca exceeded
25 trips in a rolling year. The blend changes invested exposure because
the $150 crypto cap cannot support a fee-inclusive entry at the floor.

## Descriptive results · NOT_QUALIFIED

ETF paths repeat against both lead venues. Crypto uses the matching venue.
H and P count $425 and 15% peak episodes. Open-mark audit only. All paths
had zero dust. DD is a positive loss. Flag means DD correlation <0.45.

| Variant | Lead venue | Cost × | Net % | Max DD % | Sides | H | P | Daily r | DD r | Flag |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
|crypto_dip_mr|coinbase|1|5.982678|34.343455|42|5|6|0.162697|0.484253|no|
|crypto_dip_mr|coinbase|2|-1.760986|36.585043|42|6|6|0.166119|0.459464|no|
|crypto_dip_mr|coinbase|3|-8.979712|38.735744|42|3|3|0.169324|0.435165|yes|
|crypto_dip_mr|alpaca|1|2.643479|37.813947|80|6|4|0.225535|0.377893|yes|
|crypto_dip_mr|alpaca|2|-11.673447|42.268836|80|3|3|0.227162|0.323245|yes|
|crypto_dip_mr|alpaca|3|-23.469948|46.623295|80|2|1|0.228003|0.275929|yes|
|pullback_etf|coinbase|1|32.231119|10.283718|108|0|0|0.158407|0.295016|yes|
|pullback_etf|coinbase|2|27.341331|10.601876|108|0|0|0.156152|0.309414|yes|
|pullback_etf|coinbase|3|22.456424|10.944856|108|0|0|0.153783|0.287231|yes|
|pullback_etf|alpaca|1|32.231119|10.283718|108|0|0|0.155954|0.218354|yes|
|pullback_etf|alpaca|2|27.341331|10.601876|108|0|0|0.153791|0.223806|yes|
|pullback_etf|alpaca|3|22.456424|10.944856|108|0|0|0.151513|0.184253|yes|
|safe_haven_tlt_gld|coinbase|1|9.763699|6.478059|16|0|0|0.070576|0.215388|yes|
|safe_haven_tlt_gld|coinbase|2|8.962023|6.866094|16|0|0|0.071018|0.225599|yes|
|safe_haven_tlt_gld|coinbase|3|8.169477|7.246335|16|0|0|0.071439|0.233813|yes|
|safe_haven_tlt_gld|alpaca|1|9.763699|6.478059|16|0|0|0.068939|0.210526|yes|
|safe_haven_tlt_gld|alpaca|2|8.962023|6.866094|16|0|0|0.069281|0.218933|yes|
|safe_haven_tlt_gld|alpaca|3|8.169477|7.246335|16|0|0|0.069602|0.225771|yes|

### Crypto evidence

| Venue | Trips | Annualized | Max 365d | Stop fills | Net bp/trip at 2× |
|---|---:|---:|---:|---:|---:|
|alpaca|40|365/23|32|5|-17|
|coinbase|21|1533/184|15|4|15|

Mean bp truncated toward zero to whole bp. Coinbase and Alpaca matched
158/188 active intervals. Venue daily correlations were
0.891049 / 0.886285 / 0.883210 at 1× / 2× / 3×. Alpaca had 80 sides.
Positive secondary means in cost order were [True, False, False].
Batch 9 concordance was False. ETF venue concordance does not apply.

### Conditional 2× blend

Sides in lead ETF / lead crypto / extra order. Uninvested crypto capital
stays in cash. Deltas are percentage points calculated before truncation.

| Extra | Venue | Sides | Lead net % | Blend net % | Δ net | Lead DD % | Blend DD % | Δ DD |
|---|---|---|---:|---:|---:|---:|---:|---:|
|pullback_etf|coinbase|38/0/108|99.854304|35.130962|-64.723342|10.592434|12.294638|1.702204|
|pullback_etf|alpaca|38/0/108|104.182353|35.130962|-69.051390|10.596408|12.294638|1.698230|
|safe_haven_tlt_gld|coinbase|38/0/16|99.854304|29.004526|-70.849777|10.592434|10.184770|-0.407663|
|safe_haven_tlt_gld|alpaca|38/0/16|104.182353|29.004526|-75.177826|10.596408|10.184770|-0.411637|
