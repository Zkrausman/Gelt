---
ticket: FLEET-798
issue: https://github.com/Zkrausman/Gelt/issues/610
assigned_base: 7fd677f638a57c0b99a91bdf03fd644cd2a1af2e
scope: Frozen capped-core InvVol qualification with synthetic verification only
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
holdout_accessed: false
free_parameters: 0
qualification_manifest_sha256: 7076aee92abdbd46189702bc5bbdf8ca880e18d16c7915c3f695f1d5860f5c18
---

# Capped-core InvVol qualification

The sixth digest entry is
[`barbell500-lowvol-capped-core-invvol`](../../cmd/gelt-shadow-fleet/manifests/candidates/qualification/barbell500-lowvol-capped-core-invvol.json).
Its SHA-256 above binds every byte, including the trailing newline.
Only three of the six pins select qualification replays. The original
fixed and 120d conjunction candidates retain their pins and receipt
formats. The three benchmark candidates remain ineligible.

## Frozen policy

- Rank GLD, QQQ, SMH, TLT and XLE daily using positive 120-session gain
  squared over positive population variance of 20 completed simple
  returns. Break ties in ascending symbol order. After ranking, require
  the prior SPY close to exceed the mean of 200 completed closes for
  QQQ, SMH and XLE. Missing history or equality vetoes the winner to
  cash. GLD and TLT are exempt. SPY is never purchased.
- Use `signedvar_volcap_55_20` for BTC/USD and ETH/USD. The 28-return
  BTC gate needs positive variance mass and upside at least as large as
  downside. It governs both entries and holds in the traded and control
  books. The selected breakout needs 20-return population volatility
  strictly below 4% at entry only. There is no runner-up substitution.
- Start each account with $225 in each sleeve and $50 reserved. No
  owner inventory enters the books. The separate 0.000207247 BTC floor
  remains untouched. Use the independent equal-budget control's last
  20 completed daily returns for bounded InvVol at common opens when
  both prior and pretrade equity are at a high. Split $450 within
  $150–$300 per sleeve, round the ETF share down to cents and give
  crypto the remainder. Then cap the ETF budget at $225 before transfers.
  Leave excess idle. An existing position may appreciate above budget.
- Execute at the next open with at least one session held. Base fees
  are 5 bps per ETF side and 25 bps per crypto side. Use the frozen
  1×, 2× and 3× multipliers. The historical ablation rejects a required
  sale below $10 in either the sizing control or the traded book. Apply
  the same refusal even if a later open would restore saleability.
  Equity at or below $425 or drawdown at least 15% latches a halt.
  Flatten each holding at its next saleable open without re-entry.
  Reject unsettled terminal inventory or any cash mismatch.

## Qualification boundary

The operator retains the existing single-operation argument allowlist
and private-file checks. There are no tuning flags. For a separately
authorized single shot, `PRIVATE` denotes a clean absolute path to an
owner-only 0700 directory outside repositories, with owned, single-link
0600 JSON inputs and no existing output. The manifest must be an exact
private copy. This command is documentation only. No real-data run is
authorized by this ticket.

```sh
./gelt-shadow-fleet -op qualify-barbell \
  -manifest "${PRIVATE:?}/barbell500-lowvol-capped-core-invvol.json" \
  -etf-tape "${PRIVATE}/etf.json" \
  -crypto-tape "${PRIVATE}/crypto.json" \
  -out "${PRIVATE}/qualification.json"
```

The existing qualification calendar separates retrospective overlap
from the strict window. Only prior signal history carries across the
boundary. Capital, control marks, positions, peaks and breaker latches
restart for each window and fee tier. The last ETF open can precede
the last crypto open. Each sleeve must finish flat at its own last open.
Only the strict window contributes to the gates. Require positive 2×
net return, no trips, drawdown strictly below 15% and zero dust across
the prescribed tiers. Even a passing synthetic receipt stays
`NOT_QUALIFIED`, `tier3_locked: true` and `ROUTE_SHADOW_ONLY`.
The operator publishes once without replacing an existing receipt.
Stdout contains its digest only.

## Changed files and verification

- `internal/barbell500/qualify_capped_core.go` and
  `qualify_capped_core_test.go` wire the two windows and check exact
  decimal parity, fees, signal timing, settlement and the combined halt.
- In `cmd/gelt-shadow-fleet/`, the linked manifest, `operator.go`,
  `barbell500_holdout.go` and `daily_digest.go` bind replay and reporting
  to the same pin. The corresponding `operator_test.go`,
  `barbell500_holdout_test.go`, `daily_digest_test.go` and
  `daily_digest_closed_loop_test.go` verify dispatch, immutable receipts,
  tamper refusal and the six-entry inventory.
- In `test/shadow_e2e/`, only the expected count changes in
  `daily_digest_e2e_test.go` and `closed_loop_digest_e2e_test.go`.
  This specification is `docs/specs/FLEET-798.md`.

The invented parity path included a quiet ETH entry, a signed-gate exit,
a veto at SPY equality and a later QQQ round trip while the ETF cap
bound. Exact Decimal comparisons preceded formatting. Final equity
differed by `0.000000` from the ablation center at each of 1×, 2× and
3× and by `0.000000` from the open-ended forward book at 1×. Both
sleeves were already flat before the forward comparison. Fees and
maximum drawdown matched the ablation at each tier.

The compiled operator fixture in `TestQualifyCappedCoreCLI` produced
synthetic receipt SHA-256
`06ce99169d5f8121cc7757cac4411797adfc0d544b7dbbcbe18a502ce69f51a3`.
An independent fraction calculation matched the three final equities
exactly (363335/667, 545005/1001 and 1090015/2003 USD). Linux strace
recorded no network calls. A repeated write failed with empty stdout
and left the original receipt unchanged.
