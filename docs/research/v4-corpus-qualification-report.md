# Daily paper qualification · research only

26 papers screened, 3 → 7 transferable signals (NOT_REPRESENTABLE 23 → 19). All native claims remain NOT_PROVED. Paid LLM spend $0.

0 of 19 variants passed the retrospective screen. No optimization, rank or promotion. The v3 baseline includes v2 crossovers. With the same explicit zero carry, v3 also supports the Gerritsen SMA levels (2.2), beyond the two earlier transfers. No matched yield tape was supplied. V4 adds the RSI stop (2.1), log means (2.3 and 2.5) and blend (2.7).

The [protocol](../specs/FLEET-532.md) defines the controls and thresholds. N_trials = 19 within this sweep only. Earlier searches and author trials are outside this count. The [JSON](v4-corpus-qualification-report.json) includes packet definitions, fold dates, regime returns, correlations and rejection codes.

|Batch.line|Source|v3|v4|Transfer limits or remaining gaps|
|---|---|---|---|---|
|1.1|arXiv:2511.00665v1|TRANSFER|TRANSFER|Venue transfer, author search unknown|
|1.2|arXiv:1506.01513v2|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, position_branch, same_close_execution|
|1.3|arXiv:2009.12155v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|walk_forward_selection, bitstamp_bars|
|1.4|arXiv:2602.10785v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, walk_forward_selection, intraday_resampling|
|1.5|arXiv:2206.00648v2|TRANSFER|TRANSFER|Venue transfer, baseline only. Forecast excluded|
|1.6|arXiv:2512.22476v3|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, perpetual_funding, nonlinear_blend, four_hour_clock|
|1.7|arXiv:1911.11819v2|NOT_REPRESENTABLE|NOT_REPRESENTABLE|model_forecast, asof_onchain_join, position_stops, rolling_refit|
|1.8|arXiv:2608.21888v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_candle, logistic_kernel, quarter_hour_clock|
|1.9|arXiv:2109.10662v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, joint_weights, spread_z, ou_fit, quote_fill|
|1.10|arXiv:2307.13832v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|joint_weights, volatility_scaling, signed_position, spread_z, asof_feature_join, adf_gate, hysteresis|
|1.11|arXiv:2108.11921v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, joint_weights, peer_graph, cross_section_rank|
|1.12|arXiv:1903.06033v2|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, joint_weights, open_to_close|
|1.13|arXiv:2601.07664v3|NOT_REPRESENTABLE|NOT_REPRESENTABLE|signed_position, joint_weights, cross_section_rank, weekly_clock|
|1.14|arXiv:2501.12841v3|NOT_REPRESENTABLE|NOT_REPRESENTABLE|joint_weights, risk_optimizer, covariance, turnover_penalty, weekly_clock|
|1.15|arXiv:2009.04461v2|NOT_REPRESENTABLE|NOT_REPRESENTABLE|joint_weights, risk_optimizer, covariance, liquidity_constraint, weekly_clock, monthly_clock|
|1.16|arXiv:2010.08900v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|joint_weights, risk_optimizer, joint_tail_scenarios, turnover_penalty|
|1.17|arXiv:2506.11921v1|NOT_REPRESENTABLE|NOT_REPRESENTABLE|grid_crossing, inventory_sizing, grid_reset, minute_clock|
|2.1|arXiv:2607.26188v1|NOT_REPRESENTABLE|TRANSFER|Bitstamp next open unavailable, Alpaca D−2 substitute|
|2.2|doi:10.1016/j.frl.2019.08.011|TRANSFER|TRANSFER|No dated yield, conflicting exit prose and unresolved fill|
|2.3|doi:10.1016/j.frl.2019.101396|NOT_REPRESENTABLE|TRANSFER|Unverified venue, initialization and fill|
|2.4|doi:10.1016/j.frl.2020.101495|NOT_REPRESENTABLE|NOT_REPRESENTABLE|XMR tape unavailable|
|2.5|doi:10.1111/fima.12310|NOT_REPRESENTABLE|TRANSFER|No dated yield or executable timing, seven-day calendar assumed|
|2.6|doi:10.1016/j.iref.2024.05.003|NOT_REPRESENTABLE|NOT_REPRESENTABLE|No frozen pair, band, delay, holding period or T-bill tape|
|2.7|doi:10.61996/economy.v4i1.133|NOT_REPRESENTABLE|TRANSFER|Binary long mapping and prior high/low channels assumed|
|2.8|doi:10.3390/analytics5040051|NOT_REPRESENTABLE|NOT_REPRESENTABLE|No historical cash proxy or matched 10 bp exposure cost|
|2.9|doi:10.3390/s23031664|NOT_REPRESENTABLE|NOT_REPRESENTABLE|No verified exit or fill|

## Out-of-sample windows on reused history

Net percentages include 25 bp per side and 5 / 10 / 15 bp adverse slippage. Turnover is annual gross traded NAV. DSR is a probability. BTC SMA7/21 also carries the [prior fragility veto](strategy-robustness-report.md).

|Variant|Net %|Turnover|DSR|Verdict|Reasons|
|---|---:|---:|---:|---|---|
|EMA6/95|113.59 / 109.78 / 106.03|8.458927881520|0.324455234|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|SMA7/21|60.82 / 53.89 / 47.27|20.677379265937|0.1994881708|REJECT|FRAGILE_SPIKE_FLEET_527, DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|RSI14 stop35|-7.48 / -8.58 / -9.67|5.639285254346|0.0422339468|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NONPOSITIVE_NET_5BP, NONPOSITIVE_NET_10BP, NONPOSITIVE_NET_15BP|
|SMA 1/50|166.32 / 154.35 / 142.91|21.617260141661|0.4491914448|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|SMA 1/150|131.84 / 126.34 / 120.97|11.278570508693|0.3599972645|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|SMA 5/150|103.91 / 101.28 / 98.68|6.109225692209|0.2982122183|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|SMA 1/200|95.48 / 91.80 / 88.19|8.928868319382|0.2682077166|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|SMA 2/200|88.33 / 85.34 / 82.40|7.519047005795|0.2533809497|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|ETH log 20|-48.55 / -52.65 / -56.42|39.005056342563|0.0168212194|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, ANNUAL_TURNOVER_GT_24, NONPOSITIVE_NET_5BP, NONPOSITIVE_NET_10BP, NONPOSITIVE_NET_15BP, NO_VOL_REDUCTION|
|ETH log 50|26.93 / 22.20 / 17.64|17.857736638764|0.1200342524|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|ETH log 100|10.66 / 7.07 / 3.60|15.508034449453|0.0933955434|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|ETH log 150|41.83 / 40.14 / 38.47|5.639285254346|0.1485500074|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|ETH log 200|36.68 / 34.11 / 31.58|8.928868319382|0.1368080207|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|BTC log 7|-20.70 / -33.36 / -44.01|81.769636188023|0.0287182242|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, ANNUAL_TURNOVER_GT_24, NONPOSITIVE_NET_5BP, NONPOSITIVE_NET_10BP, NONPOSITIVE_NET_15BP|
|BTC log 14|134.17 / 109.98 / 88.30|51.223507726980|0.3922076464|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, ANNUAL_TURNOVER_GT_24, NO_VOL_REDUCTION|
|BTC log 28|73.86 / 61.46 / 49.95|34.775592401803|0.2316500275|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, ANNUAL_TURNOVER_GT_24, NO_VOL_REDUCTION|
|BTC log 70|106.70 / 99.99 / 93.50|15.508034449453|0.3097447928|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|BTC log 140|88.30 / 83.28 / 78.40|12.688391822279|0.2568330161|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
|Blend 8|113.54 / 108.26 / 103.10|11.809101891897|0.3569186648|REJECT|DSR_UNDEFINED_OR_LT_0.95, BONFERRONI_UNDEFINED_OR_GT_0.05, NO_VOL_REDUCTION|
