---
ticket: FLEET-815
issue: 644
base: 9d2bee93d407b89ddb9db772f4cd6873044501e9
scope: Tier 1 offline Batch 42 crypto screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 42 preregistration

Test whether changing the BTC/USD and ETH/USD entry and exit rules
reduces crypto fees and account drawdown correlation. Freeze four rules
before staging prices. Use [fixed lowvol-capped-core](FLEET-780.md)
because both budgets are capped at $225. InvVol can allocate $300 to
crypto and is outside this comparison. Require exact control parity
with the existing fixed_25bp capped-core replay, including daily marks,
both books' fees, sides, switches, drawdown and breaker state. Refuse
the entire comparison if immediate safety changes the control.

| Rule | Entry | Exit |
|---|---|---|
| control_volcap | Frozen 55-day high, entry VolCap and BTC signed-variance gate | Frozen 20-day low or closed BTC gate |
| vol_squeeze_breakout | 20-day high and 10-day volatility strictly below 0.75 times 60-day volatility | 20-day low |
| trend200_breakout | 20-day high and close strictly above its 200-close mean | 20-day low |
| dual_confirm_2bar | Two consecutive closes strictly above the same preceding 20-close high | 20-day low |

Use strict closing-price breaks and next-open fills. Exclude the
signal close or both confirmation closes from the high. Include the
latest completed close in the SMA and population standard deviations
of daily simple returns. Compare squared volatilities exactly. Rank
eligible challengers by latest close divided by breakout level, BTC
first on ties. Hold one coin until a strict breakdown. No same-open
reversal. The three replacements inherit neither crypto gate.

Reset $500 for each venue, rule and cost. Keep $50 reserved, 0% cash,
no transfers or resizing. Appreciation may exceed the entry budget.
Use the existing daily 120-session LowVol ranking with immediate cash
veto on QQQ, SMH and XLE when SPY is at or below its 200-session mean.
Require gross buys of at least $100 ETF and $150 crypto after funding
5 and 25 bp per side respectively, multiplied by 1, 2 and 3. Reject
sales below $10. At opening equity or projected post-cost equity
≤ $425 or ≥ 15% below peak, preempt trades and latch liquidation
at that open, carrying closed markets until their next open. Never
reenter. Liquidate on the terminal open.

Use only the three [Batch 39 exports](FLEET-809.md#reproduction-and-verification)
with all calendar prefixes authenticated before payloads. Score 921
UTC days from 2023-03-05 through 2025-09-10 on each venue. Earlier ETF
sessions warm up signals only. Reject timestamps ≥ 1757548800, gaps,
duplicates, bad locks, pins or prices. No sweeps, orders or activation.

Count completed crypto buy/sell pairs. Use exact account marks after
fees for net, peak drawdown depth and Batch 38 Calmar (365/921 annual
power, growth truncated to 30 places, null for zero DD). Report signed
Pearson correlations of paired depths over all days and separately
on control underwater days. Use Batch 37 local DSR on daily simple
returns including the first mark against $500, with four trials per
venue and cost. Undefined statistics are null. These are descriptive
only. Cumulative DSR is unknown. No selection or qualification.

## Files

- `internal/barbell500/crypto_compression.go` and its test implement
  the screen, control check, accounting, statistics and boundary tests.
- `cmd/gelt-qualify/main.go`, `crypto_compression.go` and its test
  dispatch and verify the isolated CLI.
- This spec, `docs/research/batch42-crypto-compression.{json,md}`
  and `docs/research/HYPOTHESIS_LEDGER.md` record protocol and results.

## Reproduction and evidence

Commit `e85790410b5fc13e80114815fb3b6fe680189e03` froze the protocol,
CLI, replay and tests before staging. Follow the Batch 39 link above
with Batch 11 `inputs()` and a private 0700 staging directory. All three
manifest, canonical export and calendar-first SHA-256 pins matched.
The macro export has 1,288 sessions including warmup. Both crypto
exports have 921 daily observations. All end at 1757462400 UTC.
Use the calendar-first filenames from the JSON `tape_sha256` map
under `/tmp/gelt-trainval-XXXXXXXX`, with single-link 0600 files.

```sh
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -crypto-compression-screen \
  -etf-tape "$work"/macro-*.json \
  -coinbase-crypto-tape "$work"/coinbase-*.json \
  -alpaca-crypto-tape "$work"/alpaca-*.json > "$work/report.json"
cmp "$work/report.json" docs/research/batch42-crypto-compression.json
```

The [24-row receipt](../research/batch42-crypto-compression.json)
is 56,224 bytes including LF, SHA-256
`ddae4c085742f4583a74b9954133cad0c38527e13e6b2c0c63ad30218bf87fbf`.
All six controls matched the fixed replay. A separate Python Fraction
calculation rebuilt the four rules from the authenticated exports and
matched both fees, round trips, net, maximum drawdown and zero trips in
all 24 accounts. Annual growth computed at 100-digit precision reproduced
each Calmar after truncation. Independent correlations and DSR agreed
within 1.01e-9 and 5.01e-10 respectively. The [comparison](../research/batch42-crypto-compression.md)
rejects all three replacements. The shared ETF series and repeated
cost tiers limit the evidence.

Eight focused Go tests passed, including cutoff and malformed calendar
refusal, control mismatch, strict boundaries, gross floors, dust and
breaker preemption. Synthetic cases exercise behavior only. The two
research guide suites passed 30 tests. Datalake, intake and stats passed
61, 37 and 24 tests. The offline paper2agent suite passed 103 tests
using cached Python 3.12.14 and existing packages in private scratch.

## Independent review correction

The review of `ea987ac41a5531a7b97f38ea9be474a08035f6eb` found that
JavaScript `Number` returned `NaN` for the first crypto fee. The original
51,821-byte receipt reproduced byte for byte before the correction.
Fees, net, drawdown and Calmar now use 12-place `money.WireDecimal`
strings with separate numerator and denominator strings under `exact`.
Calmar remains null at zero drawdown. The rebuilt CLI reproduced all
120 exact values from the reviewed receipt. All 120 decimal fields
parsed as finite numbers, and all other fields matched. No signal,
trade or statistical calculation changed.
After the correction, nine focused compression tests and TestArchitecture
passed under the race detector. Scoped vet passed.
