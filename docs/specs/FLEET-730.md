---
ticket: FLEET-730
title: Bounded inverse-volatility allocation for the offline $500 barbell
pillar: B
risk: high
base: 70ab6d53e3c8f2a96006542066d6ec71c52d7d93
scope: Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
manifest_sha256: 2d5b913c232e38d5042af0bab3268f76b85b8277ef04c50f569c027407906d7d
---

## Run the frozen bench

```bash
env -i "$bin" -op replay-barbell500-bench -invvol \
  -etf-tape "$private/etf.json" -crypto-tape "$private/crypto.json" \
  -out "$private/bench.json" -enforce-breaker
```

Use private synthetic tapes or authenticated Train+Val prefixes ending before
2025-09-11 UTC. The operator publishes a new private report and writes its
SHA-256 receipt to stdout. Omit `-enforce-breaker` to audit all episodes
without halting. Omit `-invvol` for the original fixed bench. The existing
`-variant spyscale` cannot be combined with `-invvol`. The parser also
rejects the unrecognized spelling `-spyscale`, duplicate flags and overrides.

## Capital and timing

The compiled candidate pairs `macro6_lowvol_60` with
`crypto_55_20_volcap`. Signals use prior closes and fill at the next
available open. The [Batch 23 protocol](../research/batch23-btcgate-invvol.md)
charges 5 bp per side for ETFs and 25 bp per side for crypto, stressed
together at 1×, 2× and 3×. These rates apply to both the candidate and its
control. The original bench retains its 15 bp crypto entry.

Start each sleeve at $225 with $50 outside both books. Compute volatility
from 20 completed daily simple returns on independent fixed-cap control
marks after fees. Count cash days and carried ETF marks. Keep equal targets
during warm-up or when both variances are zero. Otherwise search whole ETF
cents using `x² × ETF variance ≤ (45000 − x)² × crypto variance`. Bound
the target to 15000–30000 cents and give crypto the exact remainder.

Reconsider the split only on shared opens when the prior decision and
previous account marks were highs and the pretrade mark is at least the
peak. During drawdown, keep the last caps and allow ordinary exits,
switches and fresh entries. On eligible opens, trim drift beyond the $25 ETF
or $50 crypto band even if caps did not change. Sell first, shift only idle
surplus toward a deficit, then buy. Each buy or add must clear the gross
$100 ETF or $150 crypto floor after allowing for fees. A fee-inclusive $150
crypto budget can leave the sleeve idle. Every step conserves account value
plus charged fees. No reserved BTC participates.

A post-cost mark at or below $425 or a loss of at least 15% from peak
trips the corresponding episode counter. Enforcement latches permanently.
Liquidate each holding at its own next available open, carrying the last
ETF mark on closed dates. Require a flat terminal book. Refuse any stranded
sale under $10 without publishing partial results.

## Files and verification

- `internal/barbell500/invvol.go` implements the allocation and replay.
  `invvol_test.go` covers exact thresholds, transfers, fees, freezes and exits.
- `internal/barbell500/batch23_parity_test.go` runs the original Fraction
  simulation behind the `batch23_trainval` build tag. It checks the pinned
  report and Batch 11 input identities before loading only the three
  approved pre-cutoff prefixes. Tapes pass through memory only.
- `cmd/gelt-shadow-fleet/barbell500_bench.go` and `barbell500_invvol_test.go`
  isolate dispatch, manifest identity, conflicting flags and audit output.
- `cmd/gelt-shadow-fleet/manifests/candidates/qualification/barbell500-volcap-lowvol-invvol.json`
  freezes the new candidate. The three prior manifests retain their bytes.
- `cmd/gelt-shadow-fleet/daily_digest.go` registers the fourth pin.
  `test/shadow_e2e/daily_digest_e2e_test.go` expects four entries.
- `test/shadow_e2e/barbell_invvol_e2e_test.go` checks the compiled operator.
  `docs/specs/FLEET-730.md` records the protocol and evidence.

```bash
go test -race -p 2 ./internal/barbell500/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
go test -p 2 -count=1 -v -tags=batch23_trainval -run ^TestBatch23Parity$ ./internal/barbell500
```

All 12 Coinbase and Alpaca comparisons matched the original Fraction
vectors exactly, with 0.000000 drift in final equity, maximum drawdown and
both sleeves' fees. Sides, switches and hard/peak episodes also matched.
The next-open cases use the public Go entry point. The delayed checks
apply one extra session per market internally, with no CLI override.
At 2× next-open costs the maximum drawdowns were 6.223566% and 6.369029%.
These are descriptive Train+Val results. They confer no trading authority.

The synthetic compiled test took 2.97 seconds including build setup.
Three invocations and receipt checks took 1.54 seconds. At exactly $425,
the 1× account halted on Friday and flattened BTC on Saturday and GLD
on Monday with zero dust. Raising one opening price by 0.000000000000000001
kept the 1× account active while the two higher-cost tiers halted.
