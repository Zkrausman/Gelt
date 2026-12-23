---
ticket: FLEET-678
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: ccef59ddfda355ea10223a8a5e9e325610c1e093
tier3_locked: true
---

# Batch 11 orthogonal bench

Freeze four variants before scoring. No tuning, search, holdout, activation,
spend or trading inference. Files are this report and
`research/campaigns/batch11_orthogonal_bench_trainval.py` and
`research/campaigns/test_batch11_orthogonal_bench_trainval.py`.

Use the FLEET-671 pinned Macro-6 and the independently pinned Coinbase
and Alpaca prefixes in the input receipts below. UTC [2023-03-05, 2025-09-11), 921 open marks. Never read a payload
extending beyond the permitted cutoff. Unavailable inputs yield explicit
missing evidence. No proxy for the lead.

## Frozen rules

- Both ETF variants follow Batch 9's every-fifth-session cadence from
  the first 2021 session and ungated 120-session positive momentum
  ranking excluding SPY. When the prior SPY close is strictly below
  its inclusive 200-session SMA, restrict ranking to TLT and GLD using
  60 or 120 sessions respectively. Cash if neither is positive.
- Crypto holds one of BTC/USD and ETH/USD. Seed EMA with the first
  close and use 2/(span+1). After 50 closes enter the strongest 20/50
  ratio strictly above 1.05, hold until strictly below 0.95.
- Separately enter the strongest positive 40-day return when population
  variance of the latest 40 daily simple returns is at most expanding
  population variance through that close (minimum 41 closes). Exit on
  either condition failing. Both crypto rules evaluate daily and wait
  until the next decision after an exit to reenter. Break ties lexically.
- Use prior closes and next opens. Follow FLEET-671 standalone $450 cap,
  inert $50 reserve, excluded owner 0.000207247 BTC, no resizing, fractional
  units, 5/5 ETF and 15/25 crypto bp entry/exit costs at 1/2/3× inside
  capital, $100/$150 entry floors and $25/$50 deadbands. Full exits
  override bands. Fail on gross exits below $10 or same-session exits.
  Close at final open. Carry ETF marks over closures. Count transitions
  to <=$425 and >=15% peak loss separately without halting the audit.
- Report sides, completed round trips, annualized and maximum rolling
  365-day exit counts (both <=25 for crypto), mean net trip bps on
  fee-inclusive spend (>=150 at 2× for crypto), and Batch 9 venue
  concordance on standalone books. ETF venue comparison inapplicable.
- Compare adjacent simple returns and running drawdown levels with
  the same-cost Batch 9 225/225 portfolio on each relevant crypto venue
  (both for ETFs). Exact rational Pearson moments, truncate displays
  toward zero to six decimals and flag strictly below 0.45 DD correlation.
  Flat series are undefined. UTC alignment does not imply simultaneous fills.

## Initial ETF-only evidence before cutoff-safe inputs

Frozen rules at `51f74d8`. Seven offline tests passed with
`python3 -m unittest research/campaigns/test_batch11_orthogonal_bench_trainval.py`.
Only synthetic fixtures cover crypto, the comparison matrix and concordance.
The socket-disabled `python3 -m research.campaigns.batch11_orthogonal_bench_trainval`
ran under the shared lock, exit 0. Aggregate JSON SHA-256
`1dbcf9840a2e1106062c2580333a0eec5761dd5c3af39adacc4dde20a70dd35b`.
Macro manifest `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf`
passed the Batch 8 checks.

| Defensive sessions | Cost × | Net % | Max DD % | Sides | $425 trips | Peak trips |
|---|---:|---:|---:|---:|---:|---:|
|60|1|68.641879|20.970477|46|0|6|
|60|2|66.464761|21.182639|46|0|10|
|60|3|64.290475|21.397845|46|0|7|
|120|1|69.434388|20.878296|44|0|5|
|120|2|67.346434|21.078296|44|0|7|
|120|3|65.261222|21.280944|44|0|7|

Zero stranded exits. No crypto files opened. Batch 7's pinned crypto
manifests require end timestamp 1773964800, beyond 1757548800. The Batch 9
loader reads and hashes those full payloads. Independently pinned in-window
crypto data is needed for both crypto variants, venue concordance and all
lead correlations. These fields remain null. No orthogonality claim.
Python-only draft. Linux delivery gates remain outstanding.

## Initial review correction

The single Luna max review of `7d6d066` remains blocked on crypto evidence.
A synthetic reproduction also showed only -0.577350 for a drawdown
correlation of -2/sqrt(12). The correction retains both displays and exact
values in daily_exact and drawdown_exact. Decode their signed hexadecimal
numerator_hex divided by the square root of radicand_hex. The strict flag
uses integer cross multiplication. Eight tests passed including irrational
and equality cases. The ETF-only CLI rerun produced byte-identical JSON.
No rule change or second review.

## Cutoff-safe Train+Val results

**NOT_QUALIFIED**. All six reconstructed Batch 9 lead paths matched the published
net, maximum DD and 30/60-day DD at six displayed decimals. This checks those
aggregates only. ETF standalone outputs matched the earlier run exactly.
All 18 standalone paths had zero dust. No 2× DD correlation was below 0.45.
The only flag was EMA on Alpaca at 3×. No variant met the DD threshold
consistently across venues and costs.

The lead venue identifies the crypto leg of the same-cost 225/225 benchmark.
Each ETF path appears twice for comparison. Crypto uses the matching venue.
H and P count entries into the $425 and 15% peak-loss episodes. Sides count
buys and sells. Returns and maximum drawdowns are percentages.

| Variant | Lead venue | × | Net % | Max DD % | Sides | H | P | Daily r | DD r | DD < .45 |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
|defensive120|coinbase|1|69.434388|20.878296|44|0|5|0.599507|0.573068|no|
|defensive120|coinbase|2|67.346434|21.078296|44|0|7|0.598996|0.568096|no|
|defensive120|coinbase|3|65.261222|21.280944|44|0|7|0.598412|0.563100|no|
|defensive120|alpaca|1|69.434388|20.878296|44|0|5|0.601170|0.514458|no|
|defensive120|alpaca|2|67.346434|21.078296|44|0|7|0.600788|0.507229|no|
|defensive120|alpaca|3|65.261222|21.280944|44|0|7|0.600340|0.500059|no|
|defensive60|coinbase|1|68.641879|20.970477|46|0|6|0.599024|0.566081|no|
|defensive60|coinbase|2|66.464761|21.182639|46|0|10|0.598433|0.560156|no|
|defensive60|coinbase|3|64.290475|21.397845|46|0|7|0.597762|0.553876|no|
|defensive60|alpaca|1|68.641879|20.970477|46|0|6|0.600691|0.508014|no|
|defensive60|alpaca|2|66.464761|21.182639|46|0|10|0.600226|0.499951|no|
|defensive60|alpaca|3|64.290475|21.397845|46|0|7|0.599690|0.491628|no|
|ema20_50|coinbase|1|42.283252|38.514421|6|2|15|0.473079|0.537280|no|
|ema20_50|coinbase|2|41.034734|38.511625|6|2|15|0.472852|0.539263|no|
|ema20_50|coinbase|3|39.789945|38.508829|6|2|15|0.472545|0.540793|no|
|ema20_50|alpaca|1|40.326046|38.588561|6|2|15|0.466130|0.453256|no|
|ema20_50|alpaca|2|39.085353|38.585759|6|2|15|0.465924|0.451071|no|
|ema20_50|alpaca|3|37.848366|38.582958|6|2|15|0.465642|0.448701|yes|
|vol40|coinbase|1|41.639396|30.064057|64|5|6|0.390627|0.737264|no|
|vol40|coinbase|2|29.534073|32.776267|64|5|9|0.389477|0.727469|no|
|vol40|coinbase|3|16.234585|35.519576|64|3|15|0.387591|0.694265|no|
|vol40|alpaca|1|48.549995|30.911773|64|2|6|0.401327|0.684803|no|
|vol40|alpaca|2|36.339199|33.449969|64|3|13|0.399208|0.653630|no|
|vol40|alpaca|3|24.284779|36.132712|64|6|13|0.396250|0.614779|no|

### Crypto turnover and concordance

| Variant | Venue | Trips | Trips/year | Max 365d | 2× net bp/trip | ≥150 bp |
|---|---|---:|---:|---:|---:|---|
|ema20_50|alpaca|3|219/184|2|1447.60|yes|
|ema20_50|coinbase|3|219/184|2|1519.80|yes|
|vol40|alpaca|32|292/23|16|147.28|no|
|vol40|coinbase|32|292/23|16|125.64|no|

Trip counts are identical at all costs. Both variants stayed within 25
trips/year. EMA had only six Alpaca sides against a minimum of 15.
The 40-day variant missed the 2× expectancy threshold on both venues.
Secondary daily means were positive at every stress. ETF concordance is inapplicable.

| Variant | Active matches | Alpaca sides | Venue daily r at 1× / 2× / 3× | Concordant |
|---|---:|---:|---|---|
|ema20_50|715/718|6|0.995917 / 0.995819 / 0.995703|False|
|vol40|351/366|64|0.974577 / 0.974388 / 0.974126|True|

### Input and run receipts

Owner-supplied pins under `/home/zack/.local/share/gelt-datalake`.
All three headers, exact inventories, ownership, modes (0700 directories,
0600 files), false holdout flags and exclusive 2025-09-11 UTC ends were
checked before bar reads. Each crypto series has 921 exact daily timestamps
from 2023-03-05 through 2025-09-10, zero gaps and zero at or past cutoff.
The adapter validates canonical manifest identity, source lineage, content
digests, exact finite OHLC and bounds. It uses Batch 9's unchanged pure
sleeve functions. Neither the overlapping directories nor holdout were opened.

| Directory | Object | SHA-256 |
|---|---|---|
|`trainval-alpaca-1d-pre20250911`|manifest|`af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07`|
|`trainval-alpaca-1d-pre20250911`|BTC/USD|`95eae46296d94f13b502e3a7f0683f721620631582bba431aae44c74f5b8f9d8`|
|`trainval-alpaca-1d-pre20250911`|ETH/USD|`b75d587e3216ae5d890131bff4b8322424271389efb9c21df13a65748407e085`|
|`trainval-coinbase-1d-pre20250911`|manifest|`ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733`|
|`trainval-coinbase-1d-pre20250911`|BTC/USD|`57ccef409a64235891e052459dbe2a8d82ab263555d9671b78d44fb3ff7f7a6a`|
|`trainval-coinbase-1d-pre20250911`|ETH/USD|`f3dd92cc859d4008c97677435c5578faeeaef6055b48781a026c225797e3992a`|
|`trainval-macro-etf-6-1d`|manifest|`165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf`|

The socket-disabled CLI under the shared lock exited 0. Aggregate JSON
(6,251,932 bytes including newline) SHA-256
`258637a4d5477a82b3591eda09d965c063e591bd7d48af90f344bde975a25fbf`.
All 48 signed radicals reproduced their displays and all 24 DD flags
matched integer comparisons. Ten focused offline tests passed. The original
blocked review remains unchanged. No new review, qualification, merge or activation.
