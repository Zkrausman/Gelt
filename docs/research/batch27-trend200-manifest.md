# Batch 27 · Did the 200-session ETF gate change the barbell?

**No measurable change in 12 matched comparisons.** Each gated replay
returned the same exact equity, maximum drawdown, fees, sides, switches
and breaker events as its ungated control. The gate added no observed
protection on this sample. Reject it as an improvement here. These
aggregate results cannot establish how often an individual signal was
vetoed or how the gate would perform in another market.

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

## Results on the full $500

All eight compiled invocations returned **EVALUATED**, exit 0, with all
four gates passing. Each pair below gives net return % / maximum DD %.
H/P counts separate $425 floor and 15% peak drawdown episodes for
control → gated. No tier halted or produced dust.

| Venue | Allocator | Cost | Low-vol control | Trend200 | H/P |
|---|---|---:|---:|---:|---|
| Coinbase | Fixed | 1× | 97.162898 / 7.506673 | 97.162898 / 7.506673 | 0/0 → 0/0 |
| Coinbase | Fixed | 2× | 92.779130 / 7.680996 | 92.779130 / 7.680996 | 0/0 → 0/0 |
| Coinbase | Fixed | 3× | 88.417445 / 7.858358 | 88.417445 / 7.858358 | 0/0 → 0/0 |
| Alpaca | Fixed | 1× | 101.356456 / 7.548416 | 101.356456 / 7.548416 | 0/0 → 0/0 |
| Alpaca | Fixed | 2× | 97.135810 / 7.723065 | 97.135810 / 7.723065 | 0/0 → 0/0 |
| Alpaca | Fixed | 3× | 92.936761 / 7.900755 | 92.936761 / 7.900755 | 0/0 → 0/0 |
| Coinbase | InvVol | 1× | 98.192360 / 5.986863 | 98.192360 / 5.986863 | 0/0 → 0/0 |
| Coinbase | InvVol | 2× | 92.107339 / 6.223567 | 92.107339 / 6.223567 | 0/0 → 0/0 |
| Coinbase | InvVol | 3× | 83.556530 / 6.658767 | 83.556530 / 6.658767 | 0/0 → 0/0 |
| Alpaca | InvVol | 1× | 97.078094 / 6.055291 | 97.078094 / 6.055291 | 0/0 → 0/0 |
| Alpaca | InvVol | 2× | 91.626179 / 6.369029 | 91.626179 / 6.369029 | 0/0 → 0/0 |
| Alpaca | InvVol | 3× | 84.249647 / 6.778555 | 84.249647 / 6.778555 | 0/0 → 0/0 |

The compiled controls reproduce the zero-extra-lag [Batch 18 center](batch18-volcap-lowvol-plateau.md)
and [Batch 23 bounded split](batch23-btcgate-invvol.md) at their original
display precision. The historical tables truncate. Here net is final equity
divided by 500 minus one. Both percentages use exact fractions rounded to
six places, ties to even. The last displayed digit can differ by one.

## Matched design

Train+Val runs from 2023-03-05 through 2025-09-10 UTC, with 921 crypto
days and 1,288 ETF sessions including history. At each ETF open the
existing daily Macro-6 low-volatility rule ranks positive 120-session
gains by gain squared over 20-session return variance. SPY stays excluded.
The selected ETF must have 200 previous closes and its last close must
strictly exceed their mean. Otherwise the ETF sleeve goes to cash without
trying the next symbol. Crypto keeps the volatility-capped 55/20 breakout.
The synthetic tests show that the gate can force an exit and re-entry.

Both accounts start with $225 per sleeve and $50 idle. Fixed uses 15/25
bp crypto entry/exit. Bounded InvVol uses 25/25 bp and a 20-day control
history with $150–$300 sleeve limits. ETF fees are 5/5 bp. Stress multiplies
all fees. Compare the two ETF rules within each row. Cross-allocator
figures are as configured and mix sizing and fee differences.

## Evidence and reproduction

The [machine-readable report](batch27-trend200-manifest.json) records the
build commit, binary digest, input pins, candidate and tape hashes, gates,
stdout hashes and results. Each paired `runs_sha256` hashes the identical
raw JSON array value of `runs` in the two reports.

Use only the three named Train+Val caches in that report. The
[Batch 11 reader](../../research/campaigns/batch11_orthogonal_bench_trainval.py)
checks canonical manifest SHA-256, payloads, calendar, exclusive cutoff
2025-09-11T00:00:00Z and `holdout_materialized: false`. No Holdout access.
Encode the validated panels as private Tape JSON with source, locked route,
session timestamps and original open/close strings per symbol. Use sorted
keys, compact separators and a trailing newline. For each venue and each
of the four listed manifests, run the compiled Go evaluator directly.

```sh
gelt-qualify -barbell-manifest "$manifest" -etf-tape "$etf" -crypto-tape "$crypto"
```

The results are descriptive. No owner BTC, broker, spend or activation
authority was involved.
