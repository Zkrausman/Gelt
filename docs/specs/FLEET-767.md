---
ticket: FLEET-767
title: Forward shadow simulation and lifecycle checks for the 120d barbell
pillar: B
base: fa146c991b00c59abdc3ab4076a5b99d789f3dd2
scope: synthetic offline replay
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Operator contract

Both operations accept one optional `-strategy lowvol|120d`. Omitting it
keeps the existing lowvol receipts, audit bytes and service invocation.
Use the same private input files for both runs and for the lifecycle audit.
The output directory must already exist with mode 0700.

```bash
"$bin" -op simulate-barbell-forward -strategy 120d -out "$private" \
  -etf-tape "$etf" -crypto-tape "$crypto"
"$bin" -op simulate-barbell-forward -strategy 120d -invvol -out "$private" \
  -etf-tape "$etf" -crypto-tape "$crypto"
"$bin" -op eval-barbell-lifecycle -strategy 120d -receipts "$private" \
  -etf-tape "$etf" -crypto-tape "$crypto"
```

| Private receipt | Strategy |
| --- | --- |
| `barbell.120d.forward.json` | `barbell500-120d-volcap-fixed` |
| `barbell.120d.invvol.forward.json` | `barbell500-120d-volcap-invvol` |

Each receipt uses the existing locked, atomic 0600 publication path. The
audit binds the fixed and inverse books in that order by receipt SHA-256.
It verifies both input hashes, the latest complete UTC day, the strategy
and mode for each filename, the summary and every exact episode. The
existing `RouteBarbell` and `EvaluateBarbell` evaluate the replayed marks.
A missing or inconsistent companion prevents the entire audit.

## Clock and capital

The first mark is $500. The forward account starts with $225 per sleeve
plus $50 in reserve. The usual 60 ETF and 55 crypto bar warmup applies.
For 120d a full 121-close ETF history also allows ETF decisions while
crypto warms up, matching the historical replay with ETF pre-roll.
The five-session clock starts at the first 2021 session when available,
otherwise at the supplied calendar's first session. A shorter observed
suffix retains that phase. Only prior closes determine the next target.
The capped crypto breakout requires 56 completed closes.

At 1× the ETF costs 5 bp per side. Crypto costs 15/25 bp for fixed and
25/25 bp for inverse volatility. The inverse book uses completed
independent control marks and $150–$300 limits totaling $450. No owner
inventory enters the account. At or below $425 or 15% off the peak,
the breaker latches. A blocked sale below $10 freezes resizing while
the other sleeve can exit. A tape boundary never forces liquidation.

## Changed files and synthetic evidence

- `internal/barbell500/forward.go` and `forward_120d.go` share the
  accounting loop and expose exact daily marks and drawdowns for 120d.
  `forward_120d_test.go` compares 59- and 73-day forward prefixes with
  the 1× enforced runs of `ReplayWithVolCap` and
  `ReplayWith120dVolCapInvVol`. Both books have exited after the same
  crash before either endpoint, so terminal liquidation has no effect.
  Tests also cover open positions, completed control returns, the
  volatility filter, blocked exits and exact episode reconstruction.
- `cmd/gelt-shadow-fleet/barbell500_forward.go` and
  `barbell500_forward_120d_test.go` cover strategy selection, private
  receipt identity, episode precision and compatibility.
- `cmd/gelt-shadow-fleet/barbell500_lifecycle.go` and
  `barbell500_lifecycle_120d_test.go` cover drawdown decay, peak recovery,
  cooldown completion, hard demotion and rejection of a structurally valid
  forged recovery date.

Run the following under the shared heavy-test lock with Go 1.26.12.

```bash
go test -p 2 -count=1 -run 'Test(Forward120d|Barbell(Forward|Lifecycle)120d|Architecture)' \
  ./internal/barbell500 ./cmd/gelt-shadow-fleet ./test/archcheck
```

The PR records verification and independent review for the frozen source.
All trading evidence is synthetic. No data collection, qualification,
orders, spend, service changes or deployment are authorized.
