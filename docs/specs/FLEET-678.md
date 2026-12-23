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

Use the FLEET-671 pinned Macro-6 and Coinbase and Alpaca Train+Val sources
only. UTC [2023-03-05, 2025-09-11), 921 open marks. Never read a payload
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

## Completion evidence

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

## Review correction

The single Luna max review of `7d6d066` remains blocked on crypto evidence.
A synthetic reproduction also showed only -0.577350 for a drawdown
correlation of -2/sqrt(12). The correction retains both displays and exact
values in daily_exact and drawdown_exact. Decode their signed hexadecimal
numerator_hex divided by the square root of radicand_hex. The strict flag
uses integer cross multiplication. Eight tests passed including irrational
and equality cases. The ETF-only CLI rerun produced byte-identical JSON.
No rule change or second review.
