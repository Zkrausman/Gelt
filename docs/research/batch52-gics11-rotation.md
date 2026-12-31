# Batch 52 · Can sector rotation improve on the six-ETF control?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY** · tier3_locked: true · holdout_materialized: false · synthetic: false

The 16-fund panel (sip) and the separate six-fund macro control (iex) share 1288 sessions including warmup. Both use timeframe=1d and adjustment=all. The different feeds limit attribution. The 2022 stress covers 251 opens. Train+Val covers 632 opens across 921 days from 2023-03-05 through 2025-09-10.

Each $500 account trades one $225 ETF sleeve. Idle cash includes the $50 reserve and unused $225 crypto budget. Each side costs 5, 10 or 15 bp. The last column ranks the three most frequently held funds by ETF sessions. Calmar is annualized and undefined at zero drawdown.

Cumulative DSR is unknown. Four hypotheses share histories across cost tiers. No qualification or activation. See the [protocol](../specs/FLEET-914.md) and [JSON receipt](batch52-gics11-rotation.json).

| Window | Cost | Rule | Net % | DD % | Calmar | Sides | Fees $ | Idle % | Breakers | Top holdings |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---|
| bear_2022 | 1× | macro6_control | 7.401397 | 3.281633 | 2.255401 | 18 | 2.043513 | 91.835253 | 0 | XLE, SMH |
| bear_2022 | 1× | gics11_def_top1_lowvol_spy200 | 0.898875 | 2.131850 | 0.421641 | 38 | 4.201573 | 55.861419 | 0 | BIL, XLP, XLU |
| bear_2022 | 1× | gics11_def_top2_invvol_spy200 | 0.992351 | 2.469170 | 0.401897 | 64 | 5.515941 | 55.875580 | 0 | BIL, XLP, XLU |
| bear_2022 | 1× | gics11_def_top2_hysteresis_10d | -2.476947 | 3.756412 | -0.659392 | 42 | 3.832984 | 56.329600 | 0 | BIL, XLP, XLU |
| bear_2022 | 2× | macro6_control | 6.989201 | 3.369248 | 2.074410 | 18 | 4.084985 | 91.818659 | 0 | XLE, SMH |
| bear_2022 | 2× | gics11_def_top1_lowvol_spy200 | 0.027236 | 2.366962 | 0.011507 | 38 | 8.370050 | 55.721945 | 0 | BIL, XLP, XLU |
| bear_2022 | 2× | gics11_def_top2_invvol_spy200 | -0.137529 | 2.829101 | -0.048612 | 64 | 10.978367 | 55.656952 | 0 | BIL, XLP, XLU |
| bear_2022 | 2× | gics11_def_top2_hysteresis_10d | -3.449506 | 4.146340 | -0.831940 | 40 | 7.594050 | 56.605091 | 0 | BIL, XLP, XLU |
| bear_2022 | 3× | macro6_control | 6.577417 | 3.457292 | 1.902477 | 18 | 6.124418 | 91.801998 | 0 | XLE, SMH |
| bear_2022 | 3× | gics11_def_top1_lowvol_spy200 | -0.836424 | 2.600774 | -0.321606 | 38 | 12.494135 | 55.613660 | 0 | BIL, XLP, XLU |
| bear_2022 | 3× | gics11_def_top2_invvol_spy200 | -0.805272 | 3.186030 | -0.252751 | 58 | 15.035508 | 55.617164 | 0 | BIL, XLP, XLU |
| bear_2022 | 3× | gics11_def_top2_hysteresis_10d | -4.190742 | 4.532604 | -0.924577 | 40 | 11.289321 | 56.875291 | 0 | BIL, XLP, XLU |
| trainval | 1× | macro6_control | 30.785227 | 6.222517 | 1.803552 | 104 | 11.706169 | 59.306972 | 0 | GLD, QQQ, SMH |
| trainval | 1× | gics11_def_top1_lowvol_spy200 | 14.388842 | 4.260410 | 1.284426 | 214 | 24.109200 | 58.437266 | 0 | XLC, XLF, IEF |
| trainval | 1× | gics11_def_top2_invvol_spy200 | 9.616655 | 4.583848 | 0.808466 | 538 | 41.409976 | 57.662355 | 0 | XLC, XLF, IEF |
| trainval | 1× | gics11_def_top2_hysteresis_10d | 20.190595 | 3.995084 | 1.892484 | 170 | 13.274581 | 58.889212 | 0 | XLC, XLF, GLD |
| trainval | 2× | macro6_control | 28.384121 | 6.460280 | 1.611209 | 104 | 23.363287 | 58.935372 | 0 | GLD, QQQ, SMH |
| trainval | 2× | gics11_def_top1_lowvol_spy200 | 9.494778 | 4.837394 | 0.756642 | 214 | 48.185742 | 57.479630 | 0 | XLC, XLF, IEF |
| trainval | 2× | gics11_def_top2_invvol_spy200 | 2.166135 | 5.951635 | 0.143307 | 534 | 82.165140 | 56.255025 | 0 | XLC, XLF, IEF |
| trainval | 2× | gics11_def_top2_hysteresis_10d | 17.421717 | 4.376571 | 1.501563 | 170 | 26.489785 | 58.407644 | 0 | XLC, XLF, GLD |
| trainval | 3× | macro6_control | 25.975271 | 6.695744 | 1.431235 | 104 | 34.952364 | 58.557664 | 0 | GLD, QQQ, SMH |
| trainval | 3× | gics11_def_top1_lowvol_spy200 | 4.537722 | 5.506990 | 0.322188 | 214 | 72.203022 | 56.475018 | 0 | XLC, XLF, IEF |
| trainval | 3× | gics11_def_top2_invvol_spy200 | -3.915201 | 7.657934 | -0.205063 | 482 | 112.050299 | 55.877385 | 0 | XLC, XLF, IEF |
| trainval | 3× | gics11_def_top2_hysteresis_10d | 12.980076 | 6.823443 | 0.726242 | 170 | 40.098426 | 57.559660 | 0 | XLC, XLF, GLD |
