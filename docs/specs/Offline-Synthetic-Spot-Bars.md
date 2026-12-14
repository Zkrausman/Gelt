---
type: Specification
title: Offline synthetic BTC and ETH five-minute bars
timestamp: 2026-12-14T03:38:33Z
status: offline-fixture-candidate
execution_enabled: false
---

# Synthetic spot bar windows

`offlinefixture.CheckSpotBars(asset, asOf, maxAge, bars)` checks one
constructed window for one asset. Callers supply a stable slice of
package-owned `SpotBar` values. The function reads the rows in place and
retains none. The package imports only `math` and `time`.

The returned `SyntheticSpotEvidence` records the requested asset when
supported, the UTC as-of instant and the first rejection reason or
`usable`. Rights always remain `unknown`. Only a usable window carries
`Source`, `LastEndUTC` and `LastAvailableUTC`. These describe the final
row. Its availability time does not establish when the entire history
became available. A usable result qualifies only the synthetic fixture.

## Time and input contract

- Require the exact requested asset `BTC` or `ETH`, a nonzero as-of time,
  a positive maximum age and at least one bar. Every row must match the
  requested asset and carry the literal source `synthetic_spot`.
- Compare instants in UTC. `Timestamp` is the inclusive start on a five-minute
  boundary. `End` is the exclusive end exactly five minutes later. Missing
  endpoints produce `unknown_interval`. A start after as-of is `future_bar`.
  A bar already started but ending after as-of is `incomplete_bar`.
- `AvailableAt` records when the completed values first became knowable in
  the fixture. Require `End <= AvailableAt <= asOf`. Missing, pre-close and
  later-than-as-of times produce `unknown_availability`,
  `premature_availability` and `future_availability`, respectively.
- Check rows in supplied order without sorting or filling gaps. Each start
  must equal the previous end. Reject duplicates, backward steps and gaps.
  All OHLCV values must be finite. The low must be positive, the open and
  close must lie within the inclusive low-to-high range, and volume may
  be zero but cannot be negative.
- Measure freshness from the last end. An age equal to the limit passes.
  A delayed release cannot refresh a stale close. Even with a generous age
  limit, the window must end at the most recent five-minute UTC boundary
  at or before as-of.

## Completion report for the reusable validator

The change starts from `68b5a4626ee32b208526c1afec7a7a2e745d8727`.

- `pkg/strategies/offlinefixture/spot_bars.go` exports the validator,
  input and evidence types and the `SyntheticSpotSource` label.
- `pkg/strategies/offlinefixture/spot_bars_test.go` runs the original
  vectors below through the public API from an external test package.
  It checks asset binding, unknown rights and withheld final-row details
  on rejection. `TestSyntheticSpotEvidence` checks UTC normalization,
  separate close and release instants, unchanged inputs and a prior
  result's independence from later input changes for both assets.
- `docs/specs/Offline-Synthetic-Spot-Bars.md` records the API, limits
  and verification.

On Linux with Go 1.26.8, the focused command passed before extraction
and after extraction, including a verbose run after extraction.

```sh
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/strategies/offlinefixture
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/strategies/offlinefixture -v
```

The staged diff passed `git diff --cached --check`. PyYAML parsed the
frontmatter and the report listed all three changed paths.

## Historical verification for PR #260

The two changed files were `pkg/strategies/offlinefixture/spot_bars_test.go`
and `docs/specs/Offline-Synthetic-Spot-Bars.md`. At #260 the test was unchanged
from `86e584ecd307f035a7c53bf432ebcf4529352c93`. Its
[earlier CI run](https://github.com/Zkrausman/Gelt/actions/runs/49199740674)
covers that prior head only. The [final #260 run](https://github.com/Zkrausman/Gelt/actions/runs/49202514414)
covered `734ff31af01a32c24be09e9f3073ebfc7770ac22`.

On Linux with Go 1.26.8, the following focused command passed with the
original specification present.

```sh
GOTOOLCHAIN=local GOPROXY=off go test -p 1 -count=1 ./pkg/strategies/offlinefixture -v
```

- `TestSyntheticSpotBars` checks three bars per asset across UTC midnight.
  At a final close of `00:00:00Z` and availability of `00:00:01Z`, the
  one-second fixture limit passes at release. One nanosecond earlier gives
  `future_availability` and one nanosecond later gives `stale_bar`. When
  availability equals close, that instant passes and one nanosecond before
  close gives `incomplete_bar`.
- `TestSyntheticSpotBarRejections` covers 19 identity, interval,
  availability and value errors. `TestSyntheticSpotWindow` covers missing
  input, ordering, continuity, the trailing interval and invalid parameters.
  `TestSyntheticSpotNonfinite` checks NaN and both infinities in each of
  the five numerical fields.

## Evidence limits

Coverage starts with the first supplied row. The fixture requires no
strategy lookback and cannot establish earlier history or continuous
collection. The synthetic label and one-second test limit establish no
provider identity, data rights, real BTC/ETH prices, revision history or
market freshness policy. The tests do not evaluate a strategy, emit trading
signals or activate a runtime. Hosted CI and fresh review must cover the
complete revision before merge.
