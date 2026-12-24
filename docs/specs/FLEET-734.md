---
ticket: FLEET-734
title: Forward shadow receipts for the fixed and inverse-volatility $500 books
pillar: B
risk: high
base: aa762b58cc6e449ca83a289979284d9f7cf860f5
scope: offline synthetic verification
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Run the compiled operation

Use absolute paths outside repositories, private 0700 directories and
single-link 0600 input files owned by the operator. The output directory
must already exist. Use a separate directory for each independent history.

```bash
"$bin" -op simulate-barbell-forward -crypto-tape "$input/daily.json" \
  -etf-tape "$input/macro.json" -out "$private" -json
"$bin" -op simulate-barbell-forward -crypto-tape "$input/daily.json" \
  -etf-tape "$input/macro.json" -out "$private" -invvol -json
```

The default writes `barbell.forward.json` for `barbell500-volcap-lowvol`.
The second command writes `barbell.invvol.forward.json` for
`barbell500-volcap-lowvol-invvol`. Each prints the receipt with `-json`
or its SHA-256 otherwise. The operation never collects data or places orders.

## Clock and accounting

The crypto input is a canonical six-product daily collector array or one
canonical frame per JSONL line. Validate all products before selecting
BTC/USD and ETH/USD. Accept the Macro-6 ETF snapshot envelope or standalone
tape, including short standalone histories. Require a contiguous suffix of
the pinned NYSE calendar through the ETF as-of and coverage of the last
completed crypto day. Match New York session dates to UTC bucket starts.
A closed ETF market carries its prior mark. ETF data after the last crypto
day cannot contribute a decision or mark. The receipt counts crypto days
and uses the final bucket's exclusive UTC end as `as_of`.

Both sleeves stay in cash until 60 ETF and 55 crypto bars have completed.
An active book can still hold cash. Existing signals use prior closes only.
The 55-day breakout needs one additional comparison close. Despite its name,
`macro6_lowvol_60` uses a 120-session gain and needs 121 closes.
Orders are simulated at opens. The tape boundary never forces a sale.

Each run starts with $225 per sleeve and a separate $50 reserve. Owner BTC
is excluded. The fixed book uses 5 bp per ETF side and 15/25 bp crypto
entry/exit costs. Batch 23 uses 25 bp on both crypto sides. Its capped
$150–$300 targets sum to $450 and use 20 completed returns of independent
fixed-cap control books. Resize only on shared opens at account highs.
Only idle surplus moves between sleeves. Entry floors are $100 ETF and
$150 crypto, with $25 and $50 deadbands respectively.

Every mark includes reserve, sleeve cash and marked positions after fees.
Equity at or below $425 or drawdown of at least 15% latches a single trip.
Each position exits at its next eligible open, even after recovery.
If a gap leaves a holding worth less than $10, continue marking the units
and retry the sale each open without blocking the other sleeve's exit.
A halted receipt can still show a holding pending that open. Replaying a
shorter or older history or clearing a recorded halt cannot replace it.

## Publication and verification

`internal/barbell500/forward.go` and its tests cover the exact account.
`cmd/gelt-shadow-fleet/main.go` dispatches to `barbell500_forward.go`.
The CLI and its tests cover private file handling, strict flags and
`gelt.barbell.forward.v1`. Both raw inputs are SHA-256 pinned. Wire amounts
use two decimal places and drawdown percentage uses six. A directory lock,
synced staging file, revalidation and atomic rename protect each publication.

`daily_digest.go` and its tests cover optional summaries directly under
`-shadow-root`. Absent or invalid receipts leave unrelated output unchanged.
`test/shadow_e2e/barbell_forward_e2e_test.go` exercises the compiled CLI
against synthetic tapes and compares the active inverse-volatility receipt
byte for byte with `testdata/wire_contracts.json`. The 91-day vector has
$535.61 equity and $150/$300 ETF/crypto targets. The longer fixture drops
both opens by 40% on July 3 and checks both books end flat after the July 4
closure. The single new vector changes the corpus SHA-256 in
`test/shadow_e2e/wire_replay_test.go` from
`a74e1bf2d57b7d79ba7adaf823b8852fda52305f3760efecaac82afb832fd946` to
`5b62130799aaddbaf3eecdb1ce657a59557343115d04b03752a5c24906751246`.
Removing that line restores the exact prior corpus bytes.

```bash
go test -race -p 2 ./internal/barbell500/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
go build -p 2 ./...
```

Evidence is synthetic and offline. No live tapes, runtime activation,
qualification or deployment are part of this ticket.
