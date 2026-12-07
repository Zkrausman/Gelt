---
type: Specification
title: M23 offline option scenario stress reporting
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

# M23: offline option scenario stress reporting

## Goal and scope

Add `risk.AnalyzeOptionStress` and `gelt stress-test INPUT.json` for
deterministic offline scenario valuation of explicitly supplied European call
and put positions. The report evaluates a caller-declared Cartesian grid over
spot multipliers, additive implied-volatility shifts and elapsed time-decay
days. It also gives descriptive supplied-IV skew by expiration/option type and
median term-structure summaries by expiration.

This is a Tier 1 caller-input model report. Positions, spot, rate, yield, IVs
and shock axes are expressly supplied and their provenance is not verified.
The implementation does not fetch market data, select or recommend a strategy,
create alerts, read accounts/configuration, invoke circuit breakers, place or
manage orders, simulate fills, infer settlement, or connect to execution.
Amounts use float64 in the caller's quote units and are not exact accounting.

## Input and bounds

`OptionStressInput` contains one underlying label; a nonzero as-of instant;
reference spot in `[0.01, 1e6]`; continuously compounded annual rate in
`[-1, 1]`; continuous annual dividend yield in `[0, 1]`; positions; and a
nonempty `OptionStressGrid`.

Each position has a unique bounded ID, `call` or `put`, strike in
`[0.01, 1e6]`, expiration from as-of through 3,650 24-hour days later, nonzero
signed quantity in `[-10,000, 10,000]`, multiplier in `[1, 10,000]`, and
caller-supplied annualized IV in `[0.01, 5]`. Repeated lots at the same expiry,
type and strike must agree on IV.

Each grid axis has 1-9 unique finite values. Spot multipliers are in
`[0.1, 10]`; a value of 1.10 raises reference spot by 10%. Volatility shifts
are additive decimal-IV changes in `[-1, 1]`; `0.10` adds ten volatility
percentage points to each position's supplied IV. Decay is in `[0, 3650]`
24-hour days after as-of. The Cartesian grid has at most 729 scenarios and the
request has at most 25,000 position/scenario cells. Axes and positions are
sorted in copied slices; the input is not mutated.

## Valuation and unavailable states

The reference marks the positions at the supplied spot, supplied IVs and zero
decay. Each scenario applies its spot multiplier, adds its IV shift to each
position IV, and subtracts decay days from each position's remaining ACT/365
model time. Per-position model values are signed by quantity and explicit
multiplier, then summed with deterministic compensated float64 accumulation
only when every position is modelable. Compensation reduces loss of small net
residuals after large signed contributions cancel; it does not make the report
exact-decimal accounting. The report's
`net_value_change` is the scenario net model value minus the complete reference
net value; it is nil if either aggregate is unavailable.

Net delta, gamma, theta, vega and rho are summed with signed quantity and
multiplier using the same compensated accumulation, only if every position
provides Greeks. Delta/gamma are per underlying unit, vega/rho per absolute
1.0 change, and theta per model year.
At exact expiration intrinsic model value is available, volatility shifts do
not affect intrinsic value, and Greeks are unavailable. A shock after any
position expiration is unavailable; no exercise, assignment, settlement or
cash proceeds are inferred. With positive time remaining, spot, time or IV
shocks outside the existing bounded `pkg/pricing` domain retain nil outputs
with coverage and a fixed reason code. At exact expiration, an IV shock does
not affect intrinsic value; the supplied in-domain IV is used only to satisfy
the pricing API and Greeks remain unavailable. Values are never clamped or
replaced by zero.

## IV surface diagnostics

Surface observations are unique expiration/type/strike tuples, unweighted by
position quantity. Repeated lots at one tuple count once, after validation that
all supplied IVs agree. Per-expiry/type skew reports observation count, minimum,
median and maximum IV. With two or more distinct strikes it also reports the
ordinary least-squares slope of decimal IV against `log(strike/reference spot)`;
with fewer strikes the slope is nil and status is `insufficient_strikes`.
If distinct strike inputs collapse to one finite-precision regression
coordinate, the slope is nil with status
`insufficient_moneyness_resolution`.

Term-structure points are sorted by expiration and report days to expiration,
unique observation count, minimum/median/maximum IV. With at least two
expirations, `slope_per_year` is the ordinary least-squares slope of median IV
against ACT/365 years; otherwise it is nil with
`insufficient_expirations`. Distinct expiry inputs that collapse to one
finite-precision year coordinate leave the slope nil with status
`insufficient_time_resolution`. These summaries do not interpolate,
extrapolate, fit a full volatility surface, predict returns or recommend a
maturity.

## CLI contract

`gelt stress-test INPUT.json` accepts one local regular file (or `-- INPUT.json`)
up to 1 MiB. It rejects invalid UTF-8, duplicate/case-aliased/noncanonical
object keys, unknown fields, omitted required fields, null values, malformed
input and trailing JSON values with a fixed stderr code. Explicit numeric zero
rates and yields remain valid; omitted or null assumptions are never silently
replaced with zero. It writes one indented deterministic JSON report, limited
to 8 MiB; failed or short writes return nonzero. It reads no credentials,
configuration, account, provider or network service. `gelt help stress-test`
and the command's `--help`/`-h` variants use static text.

## Changed files

- `pkg/risk/scenario_stress.go`: bounded input, scenario Cartesian product,
  pricing/Greek aggregates, coverage/reason reporting and descriptive IV
  skew/term-structure diagnostics.
- `pkg/risk/scenario_stress_test.go`: direct Black-Scholes references, shock
  ordering, small residual retention after large signed cancellation,
  skew/term summaries, domain/unavailable/expiry behavior, malformed inputs,
  no-mutation and concurrent determinism.
- `cmd/gelt/option_stress_cli.go`: strict bounded JSON reader, offline CLI,
  deterministic output and fixed diagnostics.
- `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`: command dispatch and help.
- `cmd/gelt/option_stress_cli_test.go`,
  `cmd/gelt/offline_main_dispatch_linux_test.go`: CLI parsing, output, help and
  dispatch regression checks.
- `pkg/risk/README.md`, `cmd/gelt/README.md`: API and command assumptions.
- `docs/specs/M23-Offline-Option-Scenario-Stress.md`: this implementation
  specification and Round 2 numeric audit update.

## Verification and review

On feature commit `4085d26`, the focused tests and repository-wide Go 1.26.1
verification passed:

- `GOTOOLCHAIN=go1.26.1 go test ./cmd/gelt ./pkg/risk -count=1`
- `GOTOOLCHAIN=go1.26.1 go build ./...`
- `GOTOOLCHAIN=go1.26.1 go test -race ./...`
- `GOTOOLCHAIN=go1.26.1 go vet ./...`
- `git diff --check master...HEAD`

Round 2's numeric audit added a scenario regression with a positive modeled
value smaller than one ULP between equal large signed values. The test failed
before the fix because the report aggregate did not retain that residual. On
Linux with Go 1.26.1, the focused regression, `go test ./... -count=1`,
`go test -race ./... -count=1`, `go build ./...`, `go vet ./...`, and
`git diff --check` passed after compensated summation was added.

Independent functional and adversarial initial reviews were performed against
the complete feature patch. The adversarial review found that omitted or null
rate/yield JSON fields could be decoded as zero; the fix now requires all
schema fields, rejects nulls, and retains explicit-zero support. Fresh
functional and adversarial remediation-delta reviews of commit `4085d26` both
reported no blocker or high findings. A final fresh review and repeat of all
required checks are run on the final reviewed head before merge; the PR's
exact-head CI and merge receipt provide that final delivery evidence.
Verification does not establish input authenticity, model adequacy,
profitability or trading fitness.
