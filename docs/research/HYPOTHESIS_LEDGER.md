# Hypothesis ledger · Batches 1–50

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Check the economic rule here before proposing a card. The frozen $500
barbell failed its single shot. The volatility-capped combination has
only descriptive Train+Val evidence. Neither permits activation.

| Batch and source | Status | Decision for the next hypothesis |
|---|---|---|
| [1 · Paper sweep](paper-sweep-gap-report.md) | superseded | 17 papers, two daily transfers. No faithful hourly translation. |
| [2 · Long-only](long-only-shortlist-batch2.md) | superseded | Nine more studies. The later v4 screen rejected all 19 pooled variants. |
| [3 · Six coins](batch3-cross-asset-campaign.md) | rejected | No robust selection among 60 daily trials. |
| [4 · Ensemble](batch4-real-ensemble-report.md) | rejected | Hourly breakout and rotation overlay lost to the AB control on risk and Sharpe. |
| [5 · Decay](batch5-real-regime-report.md) | superseded | Asset monitor only. All 18 forward returns were negative. |
| [6 · Hourly v5.2](../specs/FLEET-655.md) | superseded | Blocked before scoring. No empirical conclusion. |
| [7 · Separate sleeves](../specs/FLEET-658.md) | superseded | Only six secondary crypto sides. Different validation windows. |
| [8 · Multi-regime](../specs/FLEET-667.md) | superseded | Rotation and 55/20 inputs to Batch 9. Legacy spot history crosses the cutoff. |
| [9 · $500 allocations](../specs/FLEET-671.md) | superseded | Parallel $225 books became the frozen baseline. See the single-shot decision below. |
| [10 · Timing](../specs/FLEET-674.md) | rejected | Phase and lag checks did not establish qualification for that baseline. |
| [11 · Defensive rules](../specs/FLEET-678.md) | rejected | No consistent drawdown diversification. |
| [12 · Non-momentum](../specs/FLEET-679.md) | superseded | Crypto dip failed. See Batch 13 before considering `pullback_etf`. |
| [13 · Pullback](../specs/FLEET-681.md) | rejected | `pullback_etf` breached under delay. The third sleeve never funded. |
| [14 · ETF rotation](../specs/FLEET-683.md) | superseded | `macro6_lowvol_60` carried into 16–18. Standalone 2022 risk remains. |
| [15 · Crypto filters](../specs/FLEET-684.md) | superseded | `crypto_55_20_volcap` carried into 16–18. Sparse trades. |
| [16 · Joint downside](batch16-joint-downside-etf.md) | rejected | `joint_downside` / `joint_downside_etf` failed 14 of 24 comparisons. |
| [17 · Decorrelation](batch17-decorrelation-volcap-bench.md) | rejected | `decorrelation`, `spy_decorrelation` and `momentum20` failed. Separate barbell comparison continues in 18. |
| [18 · Sensitivity](batch18-volcap-lowvol-plateau.md) | active | Reference for capped crypto plus low-volatility ETFs. No winner selected. |
| [19 · Friction and crisis sizing](batch19-maker-crisis-alpha.md) | rejected | Maker limits lost at 70% and 85% conditional fills. Standalone SPY sizing continued to 20. |
| [20 · SPY-scaled barbell](batch20-spyscale-barbell-plateau.md) | rejected | Lower net in 12/12 cases without a maximum DD improvement over the unscaled pair. |
| [21 · Vintage readiness](batch21-vintage-macro-readiness.md) | active | AWAITING_POINT_IN_TIME_DATA. Synthetic CFTC and CPI parser checks only. No empirical score. |
| [22 · Trail and switch margin](batch22-chandelier-hysteresis.md) | active | Combined center raised net in 9/12 cases and DD in 12/12. No consistent improvement or qualification. |
| [23 · BTC gate and sleeve split](batch23-btcgate-invvol.md) | active | No ETH vetoes. The 20-day split lowered maximum DD in 12/12 cases and raised net in 5/12. No selection or qualification. |
| [24 · Sleeve drawdown throttle](batch24-dd-throttle.md) | rejected | At 8%, net fell in 11/12 combined cases and all six 2022 ETF cases. DD worsened in all six delayed combined cases. No selection. |
| [25 · Bond/equity cross](batch25-bond-equity-cross252.md) | rejected | Five completed trades. Lower account DD and lower net than both controls in every full-window case. One declining-TLT entry. |
| [26B · Native-volume CMF28](batch26b-cmf28-real-volume.md) | rejected | Train+Val CMF28 had lower net and deeper DD than VolCap in 12/12 standalone and 16/16 combined audits. At 2× fixed, lag 0, CMF28 audit net/DD was 12.745626%/17.201648% on Coinbase and 73.954316%/18.707343% on Alpaca. Breakers tripped in 13/16 CMF28 accounts and 0/16 VolCap accounts. NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true · holdout_materialized: false. |
| [27 · ETF trend gate](batch27-trend200-manifest.md) | rejected | `macro6_trend200` matched low-vol net and DD exactly in all 12 Train+Val comparisons. Zero breaker trips. No incremental protection observed. NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true. |
| [28 · Monthly ETF skewness](batch28-skew252-manifest.md) | rejected | `macro6_skew252_monthly` earned less than monthly LowVol in 24/24 combined cases with deeper DD in 18/24. Lower 2022 ETF-only DD in 6/6. Zero trips. |
| [29 · 120-session rotation with bounded InvVol](batch29-120d-invvol-manifest.md) | rejected | `macro6_120d_volcap_invvol` and `macro6_120d_donchian_invvol` reduced DD in 12/12 comparisons with fixed and raised net in 8/12. Higher net in 2024, lower in partial 2023. Research reference only. Unhedged 120d family retired on 2026-12-26. |
| [30 · Matched sizing and ETF veto](batch30-sizing-isolation-and-veto.md) | active | At 25/25 bp crypto, InvVol lowered DD in 12/12 pairs and raised net in 7/12 versus `fixed_25bp`. `macro6_monthmin_veto` vetoed 21/631 LowVol winners. Its fixed net gain came from partial 2023. No selection. |
| [31 · Rotation stability and BTC signed variance](batch31-120d-plateau-and-btc-var.md) | rejected | All 26 neighbors of `barbell500_120d_volcap_invvol` passed. `btc_monthly_signed_variance_gate` / `signedvar_55_20` raised full net in 24/24 matched pairs but raised DD in three. Research only. Unhedged 120d family retired on 2026-12-26. |
| [32 · Signed variance and VolCap](batch32-signedvar-plateau-and-conjunction.md) | rejected | All 26 neighbors of `barbell500_120d_signedvar_invvol` passed. `signedvar_volcap_55_20` kept 24/24 net gains over VolCap and all three DD increases. Partial 2023 tied throughout. No selection. Unhedged 120d family retired on 2026-12-26. |
| [33 · Conjunction plateau](batch33-conjunction-plateau.md) | rejected | All 26 neighbors of `barbell500_120d_signedvar_volcap_invvol` passed both screens. Worst drawdown was 9.438543%. Only one neighbor beat the center on both venues at 2×. No selection. Unhedged 120d family retired on 2026-12-26. |
| [34 · ETF drawdown defenses](batch34-voltarget-and-2022-bear-stress.md) | active | `macro6_lowvol_voltarget12` and `macro6_lowvol_spy200_cap225` passed the historical 2022 gate but earned less on both combined venues at 2×. Research references only. No selection. |
| [35 · Capped core isolation](batch35-capped-core-ablation-and-plateau.md) | active | The SPY veto explained the 2022 drawdown reduction. All 26 neighbors passed the fixed historical screens. Idle-cash pullbacks deepened 2022 drawdown and reduced combined net in 6/6 comparisons. No selection or qualification. |
| [36 · Crypto washout rebounds](batch36-orthogonal-crypto-washout.md) | active | Only `btc_5` passed the descriptive `crypto_washout_rebound` screen. Reject `btc_3`, `eth_3` and `eth_5`. Nine trades per venue provide limited evidence. No selection or qualification. |
| [37 · Crisis protection](batch37-crisis-convexity.md) | active | Only GLD/UUP passed the six-rule `crisis_convexity_hold` screen. Reject GLD, SHY, IEF, UUP and GLD/SHY alone. Retain the split for research only. |
| [38 · Combined overlays](batch38-combined-overlay.md) | rejected | All 36 paired alternatives reduced drawdown but lost net return and Calmar. Only the $225 GLD/UUP sleeve traded. The $150 BTC washout budget could not fund fees above its gross floor. No selection. |
| [39 · ETF hysteresis](batch39-etf-hysteresis.md) | rejected | The five-session hold gained 3.82 and 1.84 points on Train+Val at 2× but lost 6.43 points in 2022. Delaying the only rotation from January 4 to 10 explains the loss. |
| [40 · SHY carry](batch40-shy-carry.md) | rejected | All nine 2022 parking comparisons reduced net and deepened drawdown. The 18 Train+Val gains reflect just one shared veto episode. Keep the frozen control. |
| [41 · Weekly ETF cadence](batch41-weekly-cadence.md) | rejected | All 27 comparisons saved ETF fees. At 2×, `mon_weekly` and `fri_weekly` lost 6.433771 and 3.826256 points in 2022 despite Train+Val gains on both venues. All nine bear comparisons including `wed_weekly` lost net and deepened drawdown. Keep daily switching. |
| [42 · Crypto compression](batch42-crypto-compression.md) | rejected | Only `vol_squeeze_breakout` saved crypto fees against fixed `control_volcap`. At 2× it earned 52.0547% on Coinbase and 51.9779% on Alpaca. All 18 comparisons including `trend200_breakout` and `dual_confirm_2bar` lost net and deepened drawdown. No trips or qualification. |
| [43 · Veto crisis overlay](batch43-veto-crisis-overlay.md) | rejected | `veto_uup_only` and `veto_gld_uup_mom60` raised 2022 net in 6/6 cases. All nine bear comparisons deepened drawdown. `veto_gld_only` gained 0.080262 points on each Train+Val venue at 2× across only five shared veto opens. None of 27 comparisons cleared the correlation gate. Keep cash. |
| [44 · Crypto sizing and ETH relative strength](batch44-crypto-sizing.md) | rejected | Against `control_fixed_225`, `crypto_rv20_half_scale` and `crypto_vol_and_ratio_joint` gained 0.357067946015 points on Coinbase and lost 1.368402874643 points on Alpaca at 2×. `crypto_eth_btc_ratio_gate` vetoed no entries. Maximum drawdown tied in all 18 comparisons. No trips or selection. |
| [45 · Kaufman ER(20) ETF entry veto](batch45-efficiency-veto.md) | active | `er20_020` improved net and maximum DD in all nine matched cases. `er20_025` and `er20_030` lost net at all three 2022 costs. All 27 comparisons reduced ETF fees and DD. Zero trips. Descriptive only, no selection. |
| [46 · ETF drawdown scaling](batch46-dd-scale.md) | rejected | All 18 Train+Val alternatives saved ETF fees but lost net and Calmar and deepened drawdown. In 2022 the 4% and 6% cuts lost net at every cost. The 8% cut never triggered and tied control. |
| [47 · ETF entry efficiency sensitivity](batch47-er20-plateau.md) | rejected | None of four neighbors repeated the center’s 9/9 gains in both net and maximum DD. Joint improvements versus capped core were 3/9 for `er15_020`, 2/9 for `er25_020`, 8/9 for `er20_015` and 6/9 for `er20_022`. No broad plateau established. |
| [48 · ETF rank buffers and consensus](batch48-rank-buffer.md) | rejected | Both buffers cut ETF rotations in 9/9 cases and consensus in 6/9. All 27 saved ETF fees but lost net and Calmar and deepened drawdown. Top-2 and Top-3 tied in 2022. Consensus kept one bear rotation. Zero breaker trips. |
| [49 · Crypto minimum hold and deadband](batch49-crypto-deadband.md) | rejected | Five days tied control 6/6. Ten days and the 25% deadband each removed one resize and improved net 6/6 but increased spot fees 6/6. Zero trips. No 2022 crypto coverage. |
| [50 · BTC washout plateau](batch50-washout-plateau.md) | rejected | Reject a broad plateau around `btc_5`. Only `drop_8_hold_4` lost at 2× and 3×. `drop_6_hold_5`, `drop_10_hold_5`, `drop_8_hold_7`, `low15_drop_8_hold_5` and `low25_drop_8_hold_5` stayed positive on both venues. End daily price-filter screens on this tape. |

**Batches 38–40.** The 2025-09-11 through 2026-12-23 holdout is
permanently retired. No access, scoring, tuning or reuse. This applies
equally to [Batch 39](https://github.com/Zkrausman/Gelt/issues/631).

**Status key.** Active means current research reference only. Superseded
means a later study or protocol takes precedence. Rejected means the
named proposal failed its screen or subsequent qualification. These
labels guide intake and do not change historical receipts. Do not resubmit
tested variants under new names. Check [the intake registry](../../research/agent_discover/intake_cards.py)
for machine matching. Its curated history covers 3–20, 22–25 and 26B. The table adds explicit identifiers. Batch 21 awaits release evidence.
A card passing intake has no implied score.

## Batch 36 · Freeze after Batch 35

Freeze the 120d / LowVol plus VolCap / SignedVar family. No additional
Train+Val neighborhood sweeps. Keep capped core as a frozen comparator.
The [washout study](batch36-orthogonal-crypto-washout.md) preregistered
BTC and ETH at three and five bars. Both ETH horizons and three-day BTC
failed the positive 2× net requirement. Five-day BTC gained 8.3163% on
Coinbase and 8.3168% on Alpaca at 2×, with no trips at any cost tier.
Its 2× drawdown-day Pearson correlations were 0.0326 and 0.0298.
Batch-local DSR estimates were only 0.394 and 0.356. Cumulative DSR
remains unknown. No selection or qualification.

## 2026-12-26 · Unhedged 120d momentum retired

**Rejected.** The owner supplied the immutable one-shot Go qualification
verdict for `barbell500-120d-signedvar-volcap-invvol`, SHA-256
`fde688217b9f845eb59d6daa74b16b901c9f19e7aed6c5654c64b443e460144b`.
Both venues returned `NOT_QUALIFIED` with `all_passed: false`.
The owner reported these Coinbase results at 2× fees.

| Window | Net | Maximum DD | Halted |
|---|---:|---:|---|
| RETROSPECTIVE_OVERLAP | −8.62% | 15.07% | 2026-04-17 |
| STRICT_UNSEEN_HOLDOUT | −6.21% | 15.26% | 2026-11-24 |

The strict run had zero dust. No venue metrics were inferred or rerun.
Both windows are spent. Retire the entire unhedged `barbell500-120d-*`
momentum family from fitting, tuning and resubmission. The earlier
Train+Val observations remain historical records. This retirement
does not adjudicate standalone crypto filters or the LowVol controls.
Do not use the verdict to design or tune new rules.

## The frozen $500 decision

**Single-shot Holdout · status: rejected · NOT_QUALIFIED.** The owner
reported failure for manifest
`f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`.
This is the original ungated `macro6_120` plus uncapped BTC/ETH 55/20,
$225 each with $50 idle. Do not rerun the test or transfer that result
to the different Batch 18 combination.

[Qualification protocol](../specs/FLEET-682.md) and
[breaker contract](../specs/FLEET-680.md) identify the book and rules.
The protocol records synthetic verification only. The owner-disclosed
verdict is separate from those tests. Real 1× / 2× / 3× net, maximum
drawdown, breaker counts, failing gate and last common date are
**unreported** in those documents. Do not substitute synthetic figures.

- 2025-09-11 through 2026-06-30 is retrospective overlap with Batches 7–8.
- The deciding window begins 2026-07-01. Each cost tier starts flat.
  Require positive 2× net, zero trips and dust, and drawdown below 15%
  at every tier. A breaker halts entries and liquidates at the next
  available opens. Earlier descriptive audits continued after breaches.
- For new work use only authorized pinned **Train+Val < 2025-09-11 UTC**.
  The older windows below are citations only. Never inspect sealed data
  or overlapping catalogs to fill a gap.

## Reading the numbers

Returns are cumulative net percentages after the source's modeled costs.
DD denotes maximum drawdown as a positive percentage. Triples run
**1× / 2× / 3×** in that order. H and P count distinct $425 floor and
15% peak-loss episodes, respectively. Zero means reported zero, while
**unreported** means the cited evidence supplies no figure. A completed
trade is separate from a breaker trip. Rows below identify specific
books, not averages across different hypotheses. Follow the linked
reports for the full grids. Dates are inclusive unless marked exclusive.

### Batches 1–6 · prior screens and legacy clocks

**Batch 1.** The original BTC/USD hourly screen and the
[v5 review](v5-hourly-unlock-report.md) produced no faithful trade traces
from 17 crypto papers. Native window, net, DD and trips are unreported.
Two daily Alpaca BTC transfers used annual resets in 2022 through
2026-12-20 after 2021 warmup. EMA 6/95 net was 49.65% and 47.13% under
doubled slippage, with 29.13% base DD. SMA 7/21 returned 12.40% and
7.13%, with 53.64% base DD. A third tier and trips are unreported for
that replay.

**Batch 2.** Nine spot-compatible studies covering single-coin arms
including BTC, ETH and XMR had no v2 shortlist. Original replay window,
net, DD and trips are unreported. The [later v4 screen](v4-corpus-qualification-report.md)
combined both batches on daily Alpaca BTC and ETH. Its [five reused folds](v4-corpus-qualification-report.json)
start testing 2022-09-20 and end before 2026-12-21. With 25 bp taker
plus 5 / 10 / 15 bp adverse slippage per side, BTC RSI14 with a 35%
stop returned −7.48 / −8.58 / −9.67%. ETH log 100 returned
10.66 / 7.07 / 3.60%. DD and trips for those rows are unreported in the
summary. No native verification followed.

**Batch 3.** Coinbase BTC, ETH, SOL, AVAX, LTC and LINK against USD,
daily 2021-09-30 through 2026-12-21. Validation began 2024-11-18.
This campaign's own historical split began its final segment on
2025-12-05. It differs from the frozen $500 test. Each coin ran SMA,
EMA, BRK150, Donchian, RSI with and without stop, two log means and two
blends. Of 60, 38 were fragile and 22 mixed. The [published matrix](batch3-cross-asset-campaign.json)
gives BTC SMA20/100 net −30.41 / −30.55 / −30.69% and 1× DD 34.06%.
Higher-cost DD and breaker trips are unreported. The tiers vary slippage
only. The original Alpaca run lacked complete coverage.

**Batch 4.** Same six coins on Coinbase with Alpaca coverage checks,
hourly and derived daily, 2024-10-25 through 2025-10-24. The historical
run supersedes the [synthetic exercise](batch4-ensemble-report.md).
The four trials were hourly BTC Donchian 24/12, rotation, mix and overlay.
The overlay failed against the BTC SMA / ETH breakout control at every
cost. Breaker counts are unreported.

| Book | Net % | DD % |
|---|---|---|
| Hourly | −43.15 / −71.58 / −85.82 | 55.78 / 77.42 / 88.49 |
| Rotation | −25.15 / −33.64 / −41.20 | 61.17 / 62.93 / 66.46 |
| Mix | −34.15 / −52.61 / −63.51 | 55.73 / 66.69 / 73.21 |
| Overlay | 0.89 / −10.86 / −18.72 | 27.57 / 33.05 / 37.17 |
| AB control | 35.93 / 30.88 / 26.08 | 13.67 / 14.51 / 15.33 |

**Batch 5.** Daily buy-and-hold decay diagnostics on the same six coins.
The 160-day history (2026-02-05 through 2026-07-14) and forward replay
(2026-07-15 through 2026-12-21) both reused Batch 3's final segment.
BTC history net −11.51 / −12.04 / −12.57%, forward −31.18 / −31.59 /
−32.00%. DD and trips unreported. A HEALTHY detector label did not add
any name to the [roster](real-6coin-qualified-roster.md).

**Batch 6.** Six hourly Coinbase and Alpaca symbols as above. Planned
start 2023-03-05 and validation 2024-10-04 through 2025-04-14.
`regime_trend_filter`, `donchian_breakout_vol` and ETH/BTC
`pairs_spread_reversion` compiled. Separate pinned inputs and an approved
brief were unavailable. NOT_SCORED. Net, DD and trips unreported.

### Batches 7–8 · separate sleeve histories

**Batch 7.** ETF rotation ranked IBIT, ETHA, QQQ, SMH, GLD, TLT and XLE
against a SPY control from 2026-01-05 through 2026-06-30. BTC/ETH 55/20
ran from 2025-06-15 through 2026-03-19. Do not sum the sleeve returns.
The crypto sample completed only three trades on each venue. Breaker
trips unreported.

**Batch 8.** Macro-6 means SPY, QQQ, SMH, GLD, TLT and XLE. SPY was the
control or trend gate. ETF decisions ran from the first 2021 session
through 2025-09-10 after 2020 warmup. Tested 20, 60 and 120 sessions
with and without the gate. BTC/ETH 20/10, 30/15 and 55/20 used
2023-03-05 through 2026-03-19 on both venues. Breaker trips unreported.

| Batch and sleeve | Net % | DD % |
|---|---|---|
| 7 · ETF 20 | 60.15 / 59.19 / 58.24 | 13.60 / 13.63 / 13.65 |
| 7 · Coinbase | 19.42 / 18.15 / 16.87 | 26.91 / 27.58 / 28.25 |
| 7 · Alpaca | 19.67 / 18.39 / 17.12 | 26.77 / 27.44 / 28.11 |
| 8 · Macro-6 120 ungated | 133.94 / 130.99 / 128.05 | 24.80 / 24.89 / 24.99 |
| 8 · Coinbase 55/20 | 113.91 / 108.48 / 103.07 | 17.05 / 17.75 / 18.48 |
| 8 · Alpaca 55/20 | 123.27 / 118.20 / 113.16 | 16.38 / 17.02 / 17.69 |

### Batches 9–13 · the $500 benchmark and alternatives

The **common window** for Batches 9–18 is 921 daily UTC opens from
2023-03-05 through 2025-09-10. Macro-6 uses adjusted ETF sessions.
Crypto uses BTC/USD and ETH/USD on Coinbase and Alpaca. Mark at opens,
carry ETFs across closures and exclude owner BTC. Standard barbell
weights are $225 ETF, $225 crypto and $50 idle. Modeled ETF entry/exit
costs start at 5/5 bp and crypto at 15/25 bp. All subsequent figures
are Train+Val. Rows use zero extra lag unless specified. H and P are
zero at all three costs where shown as a single zero.

**Batch 9.** Every fifth ETF session, rank positive 120-session returns
excluding SPY. Pair with daily 55/20 breakout. Both 225/225 and 270/180
cleared the audit. Both $450 standalone alternatives breached the peak
limit under stress. **Batch 10** kept 225/225 and checked five ETF
start phases plus one extra tradable session of lag. The phase rows
pair median net with worst DD across phases, which can be different paths.

| Batch and case | Net % | DD % | H | P |
|---|---|---|---:|---:|
| 9 · Coinbase 225/225 | 102.88 / 99.85 / 96.84 | 10.48 / 10.59 / 10.70 | 0 | 0 |
| 9 · Alpaca 225/225 | 107.04 / 104.18 / 101.33 | 10.49 / 10.60 / 10.71 | 0 | 0 |
| 10 · Coinbase phases | 96.02 / 92.87 / 89.72 | 12.56 / 12.68 / 12.80 | 0 | 0 |
| 10 · Alpaca phases | 100.18 / 97.20 / 94.22 | 12.56 / 12.68 / 12.81 | 0 | 0 |
| 10 · Coinbase lag | 98.32 / 95.29 / 92.27 | 12.16 / 12.28 / 12.49 | 0 | 0 |
| 10 · Alpaca lag | 101.39 / 98.53 / 95.67 | 12.16 / 12.28 / 12.51 | 0 | 0 |

**Batch 11.** Standalone $450 plus $50 on the common window. Defensive
Macro-6 variants restricted selection to TLT and GLD in weak regimes.
BTC/ETH EMA and volatility rules also failed to diversify consistently.
No 2× drawdown correlation fell below 0.45.

**Batch 12.** Same standalone budget and window. The SPY-filtered
pullback and TLT/GLD safe haven had low drawdown correlation. BTC/ETH
dip reversion failed venue concordance. At 2× the sample mean was
15 bp per trade on Coinbase and −17 bp on Alpaca.

**Batch 13.** Repeated the pullback test on the common window and
2020-07-27 through 2025-09-10, including warmup. The table shows the
longer window. A separate $125/$100/$225 trial left the $100 pullback
sleeve idle on every attempt because fees put it below the entry floor.
Its lower DD cannot establish a funded diversification benefit.

| Batch and account | Net % | DD % | H | P |
|---|---|---|---|---|
| 11 · defensive60 | 68.64 / 66.46 / 64.29 | 20.97 / 21.18 / 21.40 | 0 | 6 / 10 / 7 |
| 11 · defensive120 | 69.43 / 67.35 / 65.26 | 20.88 / 21.08 / 21.28 | 0 | 5 / 7 / 7 |
| 11 · ema20_50 Coinbase | 42.28 / 41.03 / 39.79 | 38.51 / 38.51 / 38.51 | 2 / 2 / 2 | 15 / 15 / 15 |
| 11 · vol40 Coinbase | 41.64 / 29.53 / 16.23 | 30.06 / 32.78 / 35.52 | 5 / 5 / 3 | 6 / 9 / 15 |
| 12 · pullback_etf | 32.23 / 27.34 / 22.46 | 10.28 / 10.60 / 10.94 | 0 | 0 |
| 12 · safe_haven_tlt_gld | 9.76 / 8.96 / 8.17 | 6.48 / 6.87 / 7.25 | 0 | 0 |
| 12 · crypto_dip_mr Coinbase | 5.98 / −1.76 / −8.98 | 34.34 / 36.59 / 38.74 | 5 / 6 / 3 | 6 / 6 / 3 |
| 12 · crypto_dip_mr Alpaca | 2.64 / −11.67 / −23.47 | 37.81 / 42.27 / 46.62 | 6 / 3 / 2 | 4 / 3 / 1 |
| 13 · pullback_etf | 47.49 / 40.51 / 33.54 | 11.84 / 12.40 / 12.98 | 0 | 0 |
| 13 · pullback_etf +1 session | 40.10 / 33.07 / 26.00 | 14.97 / 15.79 / 16.60 | 0 | 0 / 2 / 3 |

### Batches 14–18 · what changed in the barbell

**Batch 14.** On the common window and full ETF history from 2020-07-27,
compare defensive GLD/TLT/XLE, dual 60/120 and low volatility. Despite
its name, `macro6_lowvol_60` ranks positive **120-session gain divided
by 20-session population volatility**. SPY is excluded from that ranking.
All three $450 standalone variants exceeded 15% DD in 2022 at 2×,
normal timing. The table below pairs low volatility with uncapped 55/20.

**Batch 15.** Common-window BTC/ETH alternatives included 80/30,
30/90 dual momentum and `crypto_55_20_volcap`. The last requires a
strictly sub-4% population standard deviation of 20 daily returns at
entry. With Macro-6 120, 2× account net/DD was 101.67%/10.49% Coinbase
and 106.03%/10.49% Alpaca, zero trips. The $450 Coinbase standalone cap
had 125.29% net, 15.11% DD and two peak episodes at 2×. The original
table reports only 2×. Its 1× and 3× values are unreported there.
Batch 17 supplies the matched three-tier comparison below. The slower
breakout had only 12 Alpaca sides. Dual momentum breached both venues'
peak limits in the combined 2× case.

**Batch 16.** Monthly joint downside ranked all six ETFs plus cash
against each crypto sleeve on the common window. Only three ETF entries
per path. No breaker episodes in 24 cases, yet 14 failed the comparison.
The joint selector trailed the lead by 32.81–41.25 percentage points.
Low volatility earned more with smaller DD in every case.
[Decision rule and checks](../specs/FLEET-690.md).

| Batch and combined account | Net % | DD % | H | P |
|---|---|---|---:|---:|
| 14 · Low vol + 55/20 Coinbase | 95.52 / 90.96 / 86.43 | 7.50 / 7.68 / 7.85 | 0 | 0 |
| 14 · Low vol + 55/20 Alpaca | 99.68 / 95.29 / 90.92 | 7.54 / 7.72 / 7.90 | 0 | 0 |
| 15 rule in 17 · Macro-6 120 + capped Coinbase | 104.52 / 101.67 / 98.83 | 10.39 / 10.49 / 10.58 | 0 | 0 |
| 16 · Joint + 55/20 Coinbase | 61.63 / 59.36 / 57.11 | 11.46 / 11.92 / 12.38 | 0 | 0 |

**Batch 17.** Alternate-Friday changes in BTC/ETH correlation with
SPY and the same-cadence momentum control both failed. At 2× only
one of four decorrelation cases reached 150 net bp per trade. All four
breached the peak limit. Here net and DD apply to the **$225 sleeve**,
while H and P apply to the **account with $275 idle**.

| Rule and venue | Net % | DD % | H | P |
|---|---|---|---:|---|
| Decorrelation Coinbase | 41.01 / 32.85 / 24.68 | 28.37 / 29.83 / 31.38 | 0 | 6 / 4 / 6 |
| Decorrelation Alpaca | 10.52 / 3.27 / −3.90 | 33.88 / 36.63 / 39.46 | 0 | 5 / 4 / 5 |
| Momentum20 Coinbase | 113.87 / 104.73 / 95.65 | 33.29 / 35.06 / 36.91 | 0 | 3 / 3 / 2 |
| Momentum20 Alpaca | 113.63 / 104.49 / 95.42 | 33.35 / 35.13 / 36.98 | 0 | 3 / 3 / 2 |

Separately, **0 of 24** full barbell cases breached either limit across
two ETF rules, both venues, three costs and two lags. The low-volatility
pair accounts for 12 of those cases. Its 2× DD was 7.27–7.72% across
venues and delays. [Batch 17 protocol](../specs/FLEET-691.md).

**Batch 18.** The [full results](batch18-volcap-lowvol-plateau.json)
and [frozen grid](../specs/FLEET-698.md) revisit that pair on the same
common window. Below, net and DD are for the **whole account**.

| Capped 55/20 + low volatility | Net % | DD % | H | P |
|---|---|---|---:|---:|
| Coinbase | 97.16 / 92.78 / 88.42 | 7.51 / 7.68 / 7.86 | 0 | 0 |
| Alpaca | 101.36 / 97.14 / 92.94 | 7.55 / 7.72 / 7.90 | 0 | 0 |
| Coinbase +1 session | 99.28 / 94.93 / 90.58 | 7.20 / 7.27 / 7.40 | 0 | 0 |
| Alpaca +1 session | 102.38 / 98.19 / 94.02 | 7.20 / 7.27 / 7.33 | 0 | 0 |

- **80/80 ±20% neighbors** had DD below 15% and zero breaker trips in
  all 12 cases. The worst reached **14.635810%**. The 81 settings include
  the center and vary paired channels, volatility cap, gain and volatility
  windows. No parameters were selected.
- **737 overlapping six-month slices per case** reuse the same positions
  and cash. Each slice resets its peak. No slice breached. Lowest net
  was −4.115413% from 2023-04-04 to 2023-10-04. These are dependent
  observations, with no new independent test period.
- **2022 standalone ETF only.** With $225 active and $275 idle,
  `macro6_lowvol_60` at 2× and zero added lag had **+15.83% account net,
  14.44% DD and 0 breaker trips**. The ETF sleeve alone had 24.11% DD.
  With $450 active and $50 idle the account had 29.34% net, 22.72% DD
  and five peak episodes at that same setting. All six $450 cases
  breached. No combined crypto/ETF result for 2022 was established.

### Batches 19–20 · Entry costs and crisis sizing

**Batch 19 · maker limits rejected.** The [maker experiment](batch19-maker-crisis-alpha.md)
used $225 in BTC/ETH and $275 idle over the common window, with close marks.
At both 70% and 85% conditional fills, mean maker net across 20 offsets
fell short of taker in all six venue and cost cases. At 2×, Coinbase
returned 44.21% / 53.67% against 61.67% taker, Alpaca 47.23% / 57.34%
against 66.11%. The 100% scenario was hypothetical. Daily lows cannot
establish queue priority. Do not reuse it as an execution assumption.

The separate SPY sizing test cut 2022 Macro-6 account DD at 2× from
14.44% to 6.94% with $225 active, reducing net from 15.83% to 12.22%.
At $450, DD fell from 22.72% to 11.63%. Neither scaled case tripped.
The common window showed lower net without a DD reduction at either cap.
See [all costs and offset paths](batch19-maker-crisis-alpha.json).

**Batch 20 · combined scaling rejected.** The [three comparisons](batch20-spyscale-barbell-plateau.md)
use the common window and $225/$225 plus $50 idle. Reprice every book
at 25/25 bp crypto taker and 5/5 bp ETF before stress. The scaled
center pairs capped 55/20 with low-volatility Macro-6 at full, half
or quarter budget using lagged SPY volatility. Quarter means cash
under the $100 entry floor. Results at 1× / 2× / 3× follow.

| Scaled center | Net % | DD % | H | P |
|---|---:|---:|---:|---:|
| Coinbase | 88.12 / 83.06 / 78.03 | 7.51 / 7.69 / 8.03 | 0 | 0 |
| Alpaca | 92.35 / 87.50 / 82.67 | 7.55 / 7.73 / 7.92 | 0 | 0 |

Across both venues, costs and lags, scaling gave up 8.56–8.96 percentage
points of net return without lowering maximum DD. No central book tripped
in any of 737 overlapping six-month slices per case. Worst scaled slice
net was −5.784584% (2024-12-18 to 2025-06-18). Removing the bands changed
no central scaled result. In the [full grid](batch20-spyscale-barbell-plateau.json),
226/485 neighbors cleared every case under 10% DD with no trips, 470/485
under 15%. Worst DD reached 16.932719%. No tuning or qualification.

### Batches 21–22 · Readiness and exit rules

**Batch 21.** The [vintage harness](batch21-vintage-macro-readiness.json)
requires original BTC leveraged-money releases and CPI first prints.
Historical net, DD and breaker counts remain unreported.

**Batch 22.** On the common window at Batch 20 taker costs, the
Chandelier and 5% margin center had zero breaker episodes. At 2× and
zero extra lag, Coinbase net fell from 91.81% to 83.99% and DD rose
from 7.69% to 9.76%. Alpaca net rose from 96.25% to 108.25% while DD
rose from 7.73% to 11.79%. ETF changes fell from 53 to 43 without
delay but rose to 57 with one extra session. Both fallback modes had
24/24 neighbors below 15% DD without trips across all 12 cases.
The [full matrix](batch22-chandelier-hysteresis.json) includes the
2022 standalone $225 ETF test. At 2× without delay the defensive
variant returned 13.42% with 14.13% account DD and no trips, against
15.83% with 14.44% DD for the control. No winner selected.

### Batches 23–25 · Sizing and cross-asset signals

Each row shows account **net % / maximum DD %** at 2× with one extra
session of lag. Combined cases use Coinbase with 50 bp crypto and 10 bp
ETF each way from 2023-03-05. Batch 25 uses 10 bp each way from
2021-07-30, with $225 in ETFs and $275 idle. All end 2025-09-10.
H/P counts the $425 and 15% account episodes. No qualification.

| Batch | Tested rule | Matched comparison | H/P for tested rule |
|---|---:|---:|---:|
| [23 · 20-day split](batch23-btcgate-invvol.md) | 96.41 / 6.51 | Fixed 93.95 / 7.27 | 0/0 |
| [24 · 8% throttle](batch24-dd-throttle.md) | 81.26 / 7.42 | Fixed 93.95 / 7.27 | 0/0 |
| [25 · Monthly cross-only](batch25-bond-equity-cross252.md) | 9.20 / 10.00 | Own 27.01 / 13.29, low-vol 45.21 / 15.53 | 0/0 |

### Batches 26B–28 · Volume, trend and monthly skewness

All three studies use Train+Val ending 2025-09-10 UTC. Combined books
start on 2023-03-05 with $500. The comparisons below use 2× fees and
next-open execution. Each pair gives account net % / maximum DD %.

- **[26B · Native volume](batch26b-cmf28-real-volume.md)** used 50 bp per
  crypto side and 10 bp per ETF side. CMF28 fixed audit returned
  12.745626 / 17.201648 on Coinbase and 73.954316 / 18.707343 on Alpaca.
  Across the full combined grid, 13 of 16 CMF28 accounts breached a
  breaker versus zero for VolCap. Reject the replacement.
- **[27 · Daily trend gate](batch27-trend200-manifest.md)** matched
  ungated LowVol exactly. Fixed returned 92.779130 / 7.680996 on Coinbase
  and 97.135810 / 7.723065 on Alpaca. Reject the gate as an improvement.
- **[28 · Monthly skewness](batch28-skew252-manifest.md)** fixed returned
  79.447527 / 8.883680 on Coinbase and 83.804208 / 7.969931 on Alpaca.
  Monthly LowVol returned 116.626383 / 6.923286 and 120.983063 / 6.922767,
  respectively. In the separate 2022 ETF stress, skewness reduced DD
  from 13.850245% to 8.906546% but lowered net from −0.256694% to −0.784846%.
  Reject the rotation as an improvement over the cadence-matched control.

Batches 27 and 28 used 10 bp per ETF side and 30/50 bp crypto entry/exit
for fixed, 50/50 bp for InvVol at 2×. Neither study tripped a breaker.
No selection or qualification.

### Batch 29 · Annual consistency of 120-session rotation

The [two new InvVol pairs](batch29-120d-invvol-manifest.md) reuse the
five-session ETF clock and the bounded 20-day allocation. From 2023-03-05
through 2025-09-10, VolCap with InvVol returned 106.289964% on Coinbase
and 106.046157% on Alpaca at 2× fees, with maximum account DD of
7.734395% and 7.772537%. It beat fixed VolCap on Alpaca by only 0.020771
percentage points. At 2×, ETF fees were 10 bp per side and crypto fees
were 50/50 bp for InvVol versus 30/50 bp for fixed.

Across both breakouts and all three fee tiers, InvVol earned more than
fixed in 0/12 paired 2023 slices, 12/12 in 2024 and 6/12 in 2025. The
first and last years are partial. No breaker trips. Keep as a descriptive
reference without selecting or qualifying a strategy.

### Batch 30 · Isolating the allocation effect

[Batch 30](batch30-sizing-isolation-and-veto.md) compares the same ETF
signals and VolCap breakout with identical fees. The 120-session split
raised net in 5/6 cases, daily LowVol in 2/6. Both reduced maximum
drawdown at each venue and stress. The 21-session minimum screen used
only completed closes and the already selected LowVol winner. The veto
raised net in 6/6 legacy fixed cases and 3/6 InvVol cases, lowering
drawdown in 6/6 and 1/6 respectively. Fixed trailed its ungated control
in every 2024 and partial 2025 slice. Keep the matched controls as a
research reference. No promotion or change to the frozen decision.

### Batch 31 · Parameter sensitivity and BTC return asymmetry

[The grid](batch31-120d-plateau-and-btc-var.md) varied ETF lookback
(90/120/150), ETF cadence (3/5/10) and InvVol history (15/20/30).
All 26 neighbors passed on both venues. At 2× fees the median absolute
distance from center net was 5.178904 points on Coinbase and 4.596468
on Alpaca. Five neighbors exceeded the center on both venues.

Replacing VolCap with the rolling 28-return BTC signed-variance gate
on BTC and ETH entries and holds improved net in 0/24 partial-2023,
16/24 full-2024 and 24/24 partial-2025 comparisons. No trips, no
selection and no qualification.

### Batch 32 · Signed-variance sensitivity and entry volatility

[The signed-variance grid](batch32-signedvar-plateau-and-conjunction.md)
varied the BTC window (21/28/35), ETF lookback (90/120/150 at five-session
cadence) and InvVol window (15/20/30). Both two-venue screens passed
26/26. Median distance from center net at 2× was 8.160590 points on
Coinbase and 10.181316 on Alpaca. Only one neighbor exceeded the center
on both venues.

The conjunction of the BTC gate and VolCap raised full net in 23/24
comparisons with signed variance alone. Relative to VolCap alone the
three larger drawdowns persisted on Coinbase fixed 120-session rotation.
Partial 2023 had identical BTC trades and no ETH entry across all three
rules. The 0/24 net improvements in Batch 31 were 24 ties. These are
reused Train+Val observations with no qualification or routing change.

### Batch 33 · Conjunction sensitivity

[The conjunction grid](batch33-conjunction-plateau.md) kept both the
BTC signed-variance gate and VolCap active across all 27 tuples.
At 2× fees, median absolute distance from the fixed (28, 120, 20)
center was 9.781287 percentage points on Coinbase and 10.143611 on
Alpaca. Combining 35 BTC returns with a 90-session ETF lookback produced
the six lowest venue returns across the three InvVol windows. All 162
paths avoided breaker trips. This reuses Train+Val evidence with no
change to the hypothesis, qualification or routing.

### Batch 37 · Fixed defensive holds

The [six allocations](batch37-crisis-convexity.md) tested protection
from the first open without a timing signal. At 2× costs GLD/UUP
returned 2.0460% in 2022 and 22.9419% in Train+Val. Maximum drawdowns
were 2.1113% and 2.1773%, with no trips. IEF also passed every signed
correlation test but lost 6.6480% in 2022. The split’s local DSR was
0.198 in 2022 and 0.952 in Train+Val at N=6. Cumulative DSR is unknown.
The frozen core remains unchanged. No selection or qualification.

### Batch 38 · Fixed reallocations of the $500 account

The [combined replay](batch38-combined-overlay.md) kept five fixed
budgets, three cost tiers, ETF-only 2022 and both Train+Val venues.
The funded defensive split lowered 2× drawdown by 2.3464 percentage
points on Coinbase and 2.3094 on Alpaca. Its crypto core stayed idle.
Calmar decreased on both venues and in 2022. Three of the alternatives
produced the same smaller lead plus cash. No account tripped a breaker.
Keep capped core frozen. No new signal, qualification or activation.

### Batch 40 · SHY during ETF vetoes

[Four preregistered rules](batch40-shy-carry.md) compared 0% cash with
adjusted SHY after one, three or five flat decisions. At 2× the three
rules lost 1.783400, 1.507699 and 1.317486 percentage points in 2022.
Both Train+Val venues gained 0.087378, 0.055287 and 0.048874 points
from one October–November 2023 episode. No trips or selection.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 45 · ETF entry efficiency

[ER(20)](batch45-efficiency-veto.md) compares a candidate's absolute
20-session move with its total path length. At 2× fees, the 0.20 veto
raised net by 1.164645 points in 2022 and by 4.142073 and 3.753175
on Coinbase and Alpaca. Maximum DD fell by 0.077603, 0.343590 and
0.280168 points respectively. It blocked six opens in 2022 and 75
per venue on the same Train+Val ETF history. The 0.30 veto also lost
net on both venues at 1×. Both venues agreed on all nine net and DD
directions. No independent replication, cumulative DSR or qualification.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 46 · Halving the ETF cap during drawdown

[All three thresholds](batch46-dd-scale.md) produced identical results
within each Train+Val venue and cost. Each account stepped down once
and never recovered. At 2×, net fell 13.407597 points on Coinbase and
12.353216 on Alpaca. Maximum DD rose 0.188418 and 0.287847 points.
In 2022 the 4% and 6% cuts each lowered DD by 0.117450 points at 2×
but cost 2.217354 net points. The 8% rule tied all three bear controls.
No breaker trips. Ordinary transfers also affect sleeve drawdown.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 47 · Sensitivity around ER(20) ≥ 0.20

The [four neighbors](batch47-er20-plateau.md) saved ETF fees in all
36 comparisons. Both lookback changes lost net in every Train+Val
case. The 0.15 threshold lowered maximum drawdown in all nine cases
but at 1× net fell 0.240866 points on Alpaca while rising 0.089702
on Coinbase. The 0.22 threshold raised net on both venues but lost
1.329838, 1.193576 and 1.057450 points in 2022 at 1×, 2× and 3×.
Venue directions agreed in 11/12 neighbor pairs for net and 11/12
for drawdown. No trips across 54 accounts. Keep Batch 45 descriptive.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 48 · ETF rank buffers and dual-horizon consensus

[Top-2, Top-3 and 60/120 consensus](batch48-rank-buffer.md) cut
Train+Val rotations from 50 to 16, 7 and 17 per venue. Even at 3×,
Top-3 saved over $25 in ETF fees but lost 0.492843 net points on
Coinbase and 0.495031 on Alpaca. Both venues agreed on all nine net
and DD directions. In 2022 both buffers skipped the January 4 switch
from SMH to XLE and lost 10.386898 points versus control at 2×.
Consensus waited until January 19 and lost 8.447633 points at 2×.
Keep daily switching. Shared histories provide descriptive evidence only.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 49 · Crypto minimum hold and rebalance deadband

[Six matched comparisons per rule](batch49-crypto-deadband.md) cover
Coinbase and Alpaca at 1×, 2× and 3×. All had 16 switches through cash,
no direct coin rotations and zero trips. The five-day hold never bound.
The ten-day hold deferred three resizes per replay and gained 2.693886
to 2.806302 net points. The 25% band deferred one and gained 1.206869
to 1.278192 points. Both removed one executed resize, raised Calmar and
reduced maximum DD in three cases while tying DD in three. Both paid
more spot fees every time. Reject the fee-saving hypothesis. The net
gains reflect changed exposure and cannot establish crisis resilience.
The 2022 reference has no crypto history. No selection or qualification.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 50 · BTC washout sensitivity

[Five of six neighbors](batch50-washout-plateau.md) met the descriptive
screen. The four-bar exit lost 0.052507% on Coinbase and 0.161539% on
Alpaca at 2×. The 15-close low tied the control throughout. All 18
neighbor comparisons agreed on the signs of net and its change from
control across venues. There were no breaker trips in 42 accounts.

At 2×, the nine control trades returned 8.316265% and 8.316847%.
Removing the April 9–14, 2025 trade left the lowest returns of
4.397377% and 4.440168%. All 54 single omissions stayed positive,
including at 3×. This rules out dependence on one trade in this sample.
The sharp change at four bars and shared trades limit the evidence.
Control DSR at 2× was only 0.297080 and 0.295567 against six neighbors.
Cumulative DSR is unknown. Neither venue covers 2022 crypto. No selection,
activation or further daily price-filter screens on these 921 opens.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 51 · BIL and SGOV during idle spells

[Four registered rules](batch51-tbill-carry.md) faced three cost tiers.
In 2022 the five-session rules improved net by 1.780583 to 2.316913
points when both the ETF and unused crypto budgets could park. Slower
BIL lost 0.198037 to 0.557282 points despite one fewer round trip.

In Train+Val only the ETF budget could park. Both five-session rules
made one round trip per account and lagged cash by 3.590183 to 3.712609
points across both venues and all costs. At 2× the BIL position cost
$0.443397 in fees, well below the $18.19 account shortfall. A minimum
hold can delay reentry into the core. Slower BIL never entered and
matched cash exactly. No breaker trips in 36 accounts. The shared ETF
history and single Train+Val trade limit inference. Cumulative DSR is
unknown. Retain cash. No selection, qualification or activation.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 52 · Eleven sectors and defensive ETFs

[Four ETF rules](batch52-gics11-rotation.md) ran at three side costs.
The six-fund IEX control had higher net returns than every SIP sector
rule in both windows at every tier. All three 2022 controls matched the
Batch 51 cash control on net, drawdown, Calmar and idle cash. Train+Val
here leaves the crypto budget idle. Different feeds and selection rules
limit attribution to the expanded universe.

At 2× in Train+Val, a ten-session hold reduced top-two turnover from
446 to 166 sides and fees from $67.06 to $25.12. Net rose from 3.005053%
to 13.590272%, still behind the control's 28.384121%. The hold reduced
drawdown to 4.376571% versus 6.460280% for the control, but in 2022 it
lost 3.449506% while the control gained 6.989201%. Overlapping holdings
incur both sides on basket changes. No breaker tripped in 24 accounts.
Cumulative DSR is unknown. No selection, qualification or activation.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true.

### Batch 53 · Hypothetical native USD sweep

[Four effective APYs](batch53-usd-sweep-carry.md) shared the exact Batch 51
cash trades at three fee tiers. The nine 0% controls matched on net,
drawdown, Calmar, idle share and breaker count. At 3.5% APY, 2022 gained
3.153674 to 3.172575 percentage points over idle cash. Across both
Train+Val venues the same assumption added 7.154374 to 7.730474 points.

At 2× on Coinbase, 3.5% earned $36.234373 in posted credits and $0.712410
still unposted at cutoff. Only the former entered settled cash. There
were no sweep trades, switching fees, delayed entries or breaker trips.
The Batch 51 ten-session hold lagged by up to 3.712609 points in Train+Val.
Here unchanged trades exclude lockup by construction. Positive carry
follows from assuming a positive rate on idle funds in both books.
These are neither observed broker rates nor evidence of eligibility.
Cumulative DSR is unknown. No selection or activation.
NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true · holdout_materialized: false.
