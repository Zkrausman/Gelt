---
ticket: FLEET-651
base: ec9e21d32477a17205e1bdc4b8077ab03f9bb6fe
scope: offline sealed v5.2 qualification mechanics
native_evidence: NOT_PROVED
tier3_locked: true
activation: false
---

# Sealed v5.2 replay

The existing four-argument `gelt-qualify` command and v2 dossier reader
share the sealed compiler. They now recognize the three
[FLEET-647](FLEET-647.md) rules on hourly and daily frames. Regime
selection uses all six USD pairs, Donchian uses one to six, and spread
reversion uses an ordered pair. The universe remains AVAX, BTC, ETH,
LINK, LTC and SOL. Legacy v1, hourly-only v5 and v5.1 retain their paths.

## Identity and custody

The v5.2 compiler emits sorted compact JSON without a newline. The
candidate digest includes one terminal LF under the existing factory
convention. The compiler normalizes non-pair symbols and preserves the
ratio numerator and denominator for pairs.

All [FLEET-644](FLEET-644.md) restrictions still apply. The selected
family, frozen split, plan and dataset must be pinned. The ordinary
binary has no release commitment and stops before reservation or stdin.
The independent release, exclusive first attempt, prior receipt for replay,
native object hashes and exact availability timestamps remain mandatory
on their respective paths. Synthetic tapes and manifests cannot qualify.

## Accounting boundary

Start a fresh evaluator with exactly `max(21, window + 1, atr_period)`
completed observations ending at the first scored open. No earlier
holding, peak, stop or fill survives. The last warmup close can generate
the first target. Each later close applies only at the next open. The
final close marks and liquidates the portfolio.

Map lexical target rows back to the compiled symbols before applying
prices, drift, costs and receipt columns. Keep exact rational arithmetic
and the existing downward settlement to 10^-8 USD. BTC and ETH cost
25 bps per side and the remaining four cost 50 bps. The frozen strategy
limits apply at 1×, 2× and 3×. Calibration reports cannot lower these rates.

## Files and evidence

- `pkg/backtest/sealed.go` selects the strict compiler and warmup.
- `pkg/backtest/sealed_replay.go` maps next-open targets into the existing book.
- `pkg/backtest/sealed_test.go` tests invented frames, the pre-cut breakout,
  both sides of SOL/BTC, exact stressed net units, determinism, missing
  evidence and rejection of synthetic inputs.
- `cmd/gelt-qualify/edge_test.go` runs the command with an invented family
  and empty stdin. It requires exit 1, `independent_release_required` and
  no consumed marker.
- `docs/specs/FLEET-651.md` records the scope and evidence limits.

Run under the shared heavy-test lock with Go 1.26.12.

```sh
go test -race -p 2 ./pkg/backtest/... ./cmd/gelt-qualify/... ./test/shadow_e2e/... ./test/archcheck
```

No real catalog, historical scoring, holdout access, paid call or trading
activation is part of this work. The 0.000207247 BTC reserve is unchanged.
