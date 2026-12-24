---
title: "FLEET-708 — Offline SPY sizing for the capped barbell bench"
status: implemented
scope: synthetic and pinned standalone ETF Train+Val
tier3_locked: true
activation: false
---

## Interpretation

This is an offline mechanics and parity test. **NOT_QUALIFIED** remains
the disposition. [Batch 19](../research/batch19-maker-crisis-alpha.md)
measured standalone ETF results. At $225 and 2× costs, maximum drawdown
fell from 14.435390% to 6.937997% in both the full window and the 2022
interval. The scaled $225 standalone rows had zero breaker episodes.

[Batch 20](../research/batch20-spyscale-barbell-plateau.md) rejected the
combined improvement hypothesis. Scaling reduced net return in 12 of 12
comparisons and improved maximum drawdown in none at displayed precision.
The bench keeps the existing crypto fee schedule. It does not reproduce
Batch 20's repriced controls, claim combined performance parity or authorize
qualification, deployment, paid calls or orders.

## Entry point

```sh
gelt-shadow-fleet -op replay-barbell500-bench -variant spyscale \
  -etf-tape "$PRIVATE/etf.json" -crypto-tape "$PRIVATE/crypto.json" \
  -out "$PRIVATE/scaled.json" -enforce-breaker
```

Omit enforcement for Audit. Omit the variant for the original bench.
Absolute private tape paths, strict input parsing, no-replace publication
and stdout SHA-256 follow FLEET-704. No caller can change ranks, targets,
cost tiers or manifest. The report identifies the frozen model and
source. The private parity reader authenticates the research inputs.
The operator never loads the data lake or selects a Forward strategy.

## Sizing and accounting

At open i, compute population variance of the 20 SPY simple returns
ending at close i−1. Variance preserves volatility order exactly. Compare
against sorted nearest ranks 227 and 250 from the preceding 252 completed
windows, then insert the current observation. Use the full budget during
warm-up and at or below rank 227. Strictly above rank 227 use half, and
strictly above rank 250 use one quarter. The earliest scaled open is
index 273. The five eligible ETFs still compete on positive 120-session
gain squared divided by positive 20-session variance. SPY cannot win.

The $225 fee-inclusive ETF budget falls to $112.50 or $56.25. A target
below the $100 entry floor closes the holding and stays in cash. A lower
weight trims a retained symbol only when excess exceeds $25. Increasing
weight buys only a cash-funded increment of at least $100. Price drift
alone causes no trade. Every side pays fees, and post-trade equity plus
incremental fees must equal pre-trade equity. A trim or top-up is a side
without a symbol switch, so a flat ETF book can have an odd side count.

The $225 capped crypto book and $50 reserve remain separate. Both sleeves
share the combined inclusive $425 or 15% drawdown breaker. Enforcement
permanently halts entries and liquidates each holding at its next available
open. Closure days carry the ETF mark. A sub-$10 liquidation fails closed.
Every successful tape ends flat, including after a terminal-day crossing.

## Files

- `internal/barbell500/spyscale.go` implements the sizing plan, ETF book
  and paired replay in both modes.
- `internal/barbell500/spyscale_test.go` checks the report pin, ranks,
  causal windows, resize thresholds, conservation and flat-SPY parity.
- `internal/barbell500/batch19_parity_test.go` compares standalone books
  with frozen Fraction results using the approved macro prefix only.
- `cmd/gelt-shadow-fleet/barbell500_bench.go` handles the opt-in variant.
- `cmd/gelt-shadow-fleet/barbell500_spyscale_test.go` checks the three
  manifest pins, strict arguments, default Audit and the report receipt.
- `cmd/gelt-shadow-fleet/manifests/candidates/qualification/barbell500-volcap-lowvol-spyscale.json`
  freezes the variant outside Forward discovery. Its SHA-256 is
  `7efd317b7b95d70df4b1e8171c09313b68fc3bc09b81264fc6dac5d437ababd4`.
- `test/shadow_e2e/barbell_spyscale_e2e_test.go` runs two synthetic CLI
  scenarios against a locally compiled executable.
- `docs/specs/FLEET-708.md` records the contract and evidence.

## Verification

```sh
go test -tags=batch19_trainval -count=1 -p 2 -v ./internal/barbell500 -run '^TestBatch19'
```

All 18 standalone cases matched exactly for both baseline and scaled
books. The two caps ($225 and test-only $450), three cost tiers and three
windows cover 36 results. Comparisons included initial and final equity,
net return, maximum drawdown, fees, sides, refusals, half and quarter
session counts and both breaker counts. The bear interval inherits the
full book's year-end mark. The common window starts fresh. Untagged tests
verify the oracle SHA-256 and scenario identities without private inputs.

The two compiled invocations together took 584 ms locally, including
private I/O, receipts and assertions, excluding compilation and fixture
setup. At half size the 1× Friday mark was $425 exactly. BTC flattened
Saturday and GLD Monday. The quarter-size run held ETF cash, paid no ETF
fees and admitted the later quiet crypto trade. Both reported zero dust.
A separate synthetic comparison against the pinned base bench parser
produced identical output and receipt bytes for both pre-existing replay
operations under Audit and enforcement. Both original manifests were
unchanged. No Holdout access or raw data commits.

The four-package race check, full standard and full race suites passed
on Linux with Go 1.26.12 and two workers under the shared lock. Both full
suites enabled `batch19_trainval`. A local -exec wrapper aligned TMPDIR
with GOTMPDIR for ai, aistage1 and shadow child fixtures. The first lint
run flagged a variable path in the manifest test. A directory-scoped
os.Root resolved it. The focused test and repository lint passed afterward.
Vet, build, text-mode govulncheck and diff checks passed.
