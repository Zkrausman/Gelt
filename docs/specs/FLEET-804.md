---
ticket: FLEET-804
issue: 621
scope: Batch 38 offline combined portfolio proof
batch_width: 5
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 38 protocol

Freeze before reading prices. This is a portfolio test of existing
[Batches 35–37](../research/HYPOTHESIS_LEDGER.md), with no new economic
rule per intake HISTORY and historical(). Keep exactly five initial
allocations in dollars, inclusive of entry costs.

| ID | ETF core | Crypto core | GLD | UUP | BTC five-day |
|---|---:|---:|---:|---:|---:|
| lead_100 |225|225|0|0|0|
| lead_67_glduup_33 |150|150|75|75|0|
| lead_67_btc5_33 |150|150|0|0|150|
| lead_50_glduup_50 |112.50|112.50|112.50|112.50|0|
| equal_three |150|150|75|75|0|

Each account resets with $500 and reserves $50. The last row duplicates
the second by design. A fourth $150 sleeve cannot fit. Never pool unused
bench cash. Keep the frozen lead's LowVol/SPY200, signed variance 28,
55/20 VolCap and InvVol 20 control. Scale its capped dollar targets by
lead budget / $450, retaining its high-water resize rule on the combined
book. Only idle lead surplus may move within that pair. The $450 ceiling
limits committed capital and targets. Held positions may appreciate.

Use ETF sessions in calendar 2022 with earlier closes solely for warmup.
All crypto allocations stay idle then. Reset for 921 UTC opens from
2023-03-05 through 2025-09-10 on each venue, carrying closed ETF marks.
Enter GLD and UUP once at the first available open. Use Batch 36's
ungated flat-trend, new 20-close low and three-interval loss ≥8% for
btc_5. Exit on trend resumption or after five bars. No recycling across
bench sleeves. Charge 5 bp ETF and 25 bp crypto per side times 1, 2, 3.
Require gross $100 ETF or $150 crypto entry after funding fees. Count
unfilled entry signals while flat, once per open per leg, excluding
resizes of held positions. A static leg has one opportunity. A sale
below $10 invalidates settlement. One post-cost latch at equity ≤$425
or drawdown ≥15% blocks reentry. Exit at the next open or final open.

Compute net and drawdown on exact aggregate marks including the starting
$500 peak. Idle percentage is 100 × summed post-trade cash including
reserve / summed equity. Calmar is annual compound return / maximum
drawdown, null at zero drawdown. Use one year for 2022 and 921/365 years
for Train+Val. Project only the fractional power to 30 places by integer
root extraction. Report 12-place decimal displays with exact integer
pairs for the five rational measures. Subtract matched lead metrics
before display. No ranking, optimization, new DSR claim or qualification.

## Scope

- `internal/barbell500/combined_overlay.go` and its test implement the
  accounting, frozen baseline parity, shared latch and fee-floor checks.
- `cmd/gelt-qualify/main.go`, `combined_overlay.go` and its test dispatch
  the operation and verify synthetic outputs and refusals through main.
- This spec, `docs/research/batch38-combined-overlay.{json,md}` and
  `docs/research/HYPOTHESIS_LEDGER.md` retain the evidence.

## Reproduction and pins

Commit `a678293900b447d76032ba290e7cc60404780658` registered and wired
the five allocations, protocol and synthetic tests before price access.
Follow the [Batch 37 input contract](FLEET-797.md#input-contracts) and
[Batch 36 export procedure](FLEET-789.md#files-and-reproduction).
Under `~/.local/share/gelt-datalake/` use only the four literal children
below. Never enumerate the parent. Match the three Batch 11 header pins
and the crisis envelope before reading bars. Verify provenance, payload
SHA-256, ownership, file modes, aligned dates and exclusive cutoff
1757548800. The final timestamp was 1757462400 on all four inputs.

| Root | Nested manifest SHA-256 | Staged bytes or crisis envelope SHA-256 |
|---|---|---|
| trainval-macro-etf-6-1d | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` | `f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d` |
| trainval-coinbase-1d-pre20250911 | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` | `02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d` |
| trainval-alpaca-1d-pre20250911 | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` | `f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684` |
| trainval-crisis-etf-4-1d | `14f7339472042f948d27b3d022d2b21a6f30fc00514e28460ab3faee30c7ba9a` | `ff5e112247703558dab4394643e182f6ebdda6b1f374927d62021fc753aa69ad` |

With umask 077, create `work` using `mktemp -d /tmp/gelt-trainval-XXXXXXXX`.
Use Batch 11 `inputs()` and `research.factory.ledger.encode` as in
[FLEET-776](FLEET-776.md#reproduction). Keep raw inputs outside Git.
Run from the checkout root under the shared heavy-test lock.

```sh
export GOMAXPROCS=2 GOFLAGS=-buildvcs=false GOTOOLCHAIN=go1.26.12
export GOTMPDIR="$HOME/.cache/gotmp" GOPROXY=off GOWORK=off
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -op replay-combined-overlay \
  -crisis-etf-tape "$HOME/.local/share/gelt-datalake/trainval-crisis-etf-4-1d" \
  -etf-tape "$work/macro.json" -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/report.json"
cmp "$work/report.json" docs/research/batch38-combined-overlay.json
```

## Evidence

The [103,784-byte receipt](../research/batch38-combined-overlay.json)
including LF has SHA-256
`fdebcf110934aaa2edb89198fb90ef4ba72d13f397ad6fafca9c59c3a8ddeda8`.
Side and floor vectors follow the five leg columns in registration order.
The [complete matrix](../research/batch38-combined-overlay.md) shows
lower net, DD and Calmar for all 36 alternatives versus their controls.
No breakers fired. Only the $225 defensive allocation funded both legs.
Its reduced lead never bought crypto. The two $75 legs always deferred,
as did 14 washout signals per venue per tier. These rows cannot establish
a diversification benefit for a funded BTC rebound position.

Synthetic tests matched every baseline mark, fee total and maximum DD
against the existing paths at all tiers, checked joint liquidation and
fee conservation, and drove the CLI through cutoff and lock refusals.
An independent Fraction check tied all nine observed controls to Batch
35 (2022) and Batch 36 (both venues) exactly on equity, DD and fees.
All 45 net identities, displayed measures and matched differences were
checked against the exact pairs using 70-digit decimal arithmetic for
annualization. Scoped vet, lint and 30 synthetic Python tests passed.
No Holdout, external requests, orders or activation.
