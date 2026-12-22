"""Batch 4 preregistration. Synthetic diagnostics only, never market evidence."""
from research.datalake import lake


TRIALS = {
    "hourly": {"hourly": 1},
    "rotation": {"rotation": 1},
    "mix": {"hourly": .5, "rotation": .5},
    "overlay": {"ab": .5, "hourly": .25, "rotation": .25},
}
PROTOCOL = dict(
    schema="gelt.batch4.protocol.v1", N_trials=4, trials=TRIALS, benchmark="ab",
    hypothesis="Overlay improves annualized daily Sharpe and reduces maximum close drawdown vs AB.",
    evidence="SYNTHETIC_ONLY", historical_holdout=None,
    symbols=lake.SYMBOLS, start="2030-01-01T00:00:00Z",
    warmup_days=152, scored_days=365, warmup_seed=56601, holdout_seed=56602,
    generator="Hourly log increments: common N(0,.003) + independent N(0,.004) per coin, no drift. "
              "Start at 100, continuous opens, extrema at endpoints. Separate RNGs by partition.",
    hourly=dict(schema="crypto-rules/v5", venue="alpaca", symbol="BTC/USD", timeframe="1h",
                position="LONG", cash="zero", min_hold_hours=0, cooldown_hours=0,
                session_utc_start=0, session_utc_end=0, atr_period=0, atr_trail_mult_bps=0,
                signals=[dict(kind="donchian_channel", n=24, m=12)]),
    rotation=dict(method="raw", k=2, buffer=1, period_days=7, lookback_days=30),
    accounting="Static initial capital sleeves, no transfers, continuous units, close marks, "
               "no terminal sale. H-1 and D-1 available at open, AB uses D-2.",
    fee_bps=25, slippage_bps=[5, 10, 15],
    regime="Prior BTC 30-day return: bull >5%, bear <-5%, otherwise sideways.",
    gate="Require PBO <0.5, SPA and White RC <=0.05 vs AB for all four columns jointly, "
         "overlay-only SPA and RC <=0.05 and strictly better overlay Sharpe and smaller drawdown at EVERY cost. "
         "Undefined metrics or fewer than 15 trades in any column withhold inference. "
         "CSCV S=8, stationary bootstrap seed 552, mean block 10, 2000 draws.",
    stress=dict(scenarios=["crash", "bear", "spread", "flash", "chop", "outage", "stale"],
                seed=564, context_seed=56603,
                design="Separate BTC stress with five synthetic peer paths. Daily BTC bars "
                       "interpolated O-L-H-C over three eight-hour legs, assumed order only. "
                       "Add 22.5 bp per side across entire spread scenario for excess half-width. "
                       "Withhold outage/stale paths, no gap filling or fresh marks."),
)
