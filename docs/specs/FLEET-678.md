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
