# Batch 2 • Long-only crypto

**No backtest shortlist.** Nine distinct studies supplied a spot-compatible
single-coin arm. Only one is a new in-scope arXiv version. Eight are supplemental
journal studies. This falls short of 15–20 even counting both groups. No arm
earns `MATCHES_V2`, a rank or a FLEET-523 handoff.

The [intake](../../research/intake/public-sweep-batch2.jsonl) follows this table
in order. **Every row is NOT_REPRESENTABLE under both versions.** FLEET-498 v1
accepts hourly Alpaca BTC/USD return comparisons. Each trace lists v1 gaps.
For the proposed v2 assessment remove only `daily_clock`, `ma_pair` and
`cross_event`. Remaining blockers below are sufficient to refuse each arm.
A per-coin test qualifies independently of pooled statistics. Spot-compatible
describes exposure only. It establishes neither a venue nor a tradable feed.

| Line and primary text | Published arm | What still blocks v2 |
|---|---|---|
| 1 [Molnar v1](https://arxiv.org/pdf/2607.26188v1#page=6) §§3, 4.1–4.4 | Bitstamp BTC/USD, discrete design (a). Wilder RSI(14) <30 at close, next open entry, exit at ≥55, 35% stop on daily lows. | RSI and intrabar stop execution. Do not import design (b)'s lag into the stop test. |
| 2 [Gerritsen et al.](https://dirkgerritsen.nl/uploads/gerritsen_et_al_2020_bitcoin_trading_rules.pdf#page=5) §§2.2–2.3, App A | Second allocation only. SMA pairs 1/50, 1/150, 5/150, 1/200, 2/200. Buy on cross and while above. Otherwise earn interest. | Cash yield. Sell prose reverses the operands inconsistently with the inequality. UTC boundary and executable fill unresolved. |
| 3 [Grobys et al.](https://osuva.uwasa.fi/server/api/core/bitstreams/6d20e4ef-7741-419e-b2ea-0cb103bfa1dd/content#page=2) §§2.1–2.2 | ETH example, positive log-price spread to its 20/50/100/150/200-day mean buys until sell. | Mean of logs and ETH support. No verified venue-specific fill. |
| 4 [Ahmed et al.](https://osuva.uwasa.fi/server/api/core/bitstreams/1655ff2c-b83f-4d98-b737-2dbf539e2c4a/content#page=2) §§2.1–2.2, n. 3 | XMR example, same horizons on a distinct privacy-coin sample. Sell ends the long. | Mean of logs and XMR support. Neither study pins a flat-to-long event on initialization. |
| 5 [Detzel et al.](https://apps.olin.wustl.edu/faculty/liuh/Papers/Bitcoin_Predictability.pdf#page=18) eqs. 9–11, 15–16 | January 2020 draft. Positive log deviation buys BTC, otherwise earn interest. 1/2/4/10/20 weeks, calendar alternatives in n. 11. | Mean of logs and cash yield. Same-index signal and return do not establish executable timing. |
| 6 [Deprez and Frömmel](https://backoffice.biblio.ugent.be/download/01HY3C3S169G1N6QNYR55NZMFB/01HY60XZGZYHNQ6188MSVJT0SG#page=18) §§2, 3.2, App B.1, B.8 | Daily Bitstamp midnight UTC. Prior position earns BTC on buy (SMA ties long), otherwise T-bill carry. | Cash yield. No single frozen pair, band, delay and holding period from the grid. |
| 7 [Putri and Sanjaya](https://www.enigma.or.id/index.php/economy/article/download/133/216/#page=3) §§2.3–2.4, Table 5 | Unlevered variant. Eight equally weighted signals through t for next-day return. SMA 50/100/200, momentum 63/126/252, channels 20/10 and 55/20. | Donchian state and fractional blend. Exact long-only mapping unresolved. Exclude 2× primary sizing. |
| 8 [Phothong et al.](https://www.mdpi.com/2813-2203/5/4/51) §6.9, Table 11 | BTC, lagged RV20, 40% annual target, cap one, cash proxy, 10 bp per turnover unit. | Continuous realized-volatility sizing and cash yield. Separate from alert policies. |
| 9 [Zatwarnicki et al.](https://www.mdpi.com/1424-8220/23/3/1664) §§3.2–3.4, 4.4.2 | BTC sleeve of the long-only arm, daily RSI(14) in 0–30. | RSI. Exit and fill unresolved. No assumed 70 exit. |

**Next primitive by coverage is cash yield** (2, 5, 6, 8). A dated cash
return series would address four arms. Among price signals, a rolling mean
of log prices covers three (3–5). Neither addition alone clears a paper.
A next-open fill, midnight UTC cutoff or zero yield would be a new research
assumption wherever the source leaves it open. No such substitution was made.

## Screened separately

- [King et al. §4.1, Table 3](https://arxiv.org/pdf/2403.00770v1#page=13)
  report long trades separately within a two-direction simulation. No isolated
  flat-state policy verified. [On Bitcoin Price Prediction](https://arxiv.org/pdf/2504.18982v1)
  explicitly allows shorts in its mean-reversion comparison.
- [Hourly momentum, Table 4](https://arxiv.org/pdf/2606.00060v1#page=16)
  has a long/flat column but uses USD-margined futures.
  [Catching Crypto Trends §4](https://concretumgroup.com/wp-content/uploads/2026/02/Catching-Crypto-Trends.pdf#page=10)
  permits 200% exposure. [Johansson and Boyd](https://arxiv.org/abs/2412.02654v1)
  allocate jointly. None supplies a counted spot arm here.
- [Grayscale](https://research.grayscale.com/reports/the-trend-is-your-friend-managing-bitcoins-volatility-with-momentum-signals)
  and [CoinQuant](https://www.coinquant.ai/blog/golden-cross-strategy-backtest-ethereum)
  remain practitioner leads only.

The date field pins arXiv submission (1), online release (2–3), acceptance
printed on the article (4), author draft (5), preprint (6) or publication
(7–9). DOI links identify works. The links above identify the texts screened.
Rows 2 and 5 used publicly indexed primary passages, 8 and 9 publisher HTML.
These four lack downloaded PDF bytes and carry null digests. No performance
or data rights were verified.
