---
type: specification
title: M20 Portfolio Greeks read-only risk report
status: implemented
---

## Outcome and authority

M20 adds a standalone read-only portfolio risk aggregation API in `pkg/risk` and
the offline `gelt risk-report INPUT.json` command. Both operate only on
caller-supplied option positions and optional equity/limit values. The API and
command do not load configuration, accounts, market data, providers, strategies
or execution state; they cannot select, recommend, allow, block, alert, or
execute a trade. Each report marks its source basis as
`caller_supplied_unverified`.

## Input assumptions and calculations

Each position has a unique nonempty ID, an underlying label, `call` or `put`
type, nonzero signed quantity, and positive contract multiplier. Positive
quantity represents a long position; negative quantity represents a short
position. Option mark and underlying spot are USD per share. Delta, gamma,
theta, and vega are already computed per option share using the caller's
convention. The report multiplies each Greek by signed quantity and contract
multiplier. It does not price options, derive Greeks, normalize vendor units,
or verify the input source.

Gross option market value sums absolute position mark times signed quantity and
multiplier; net option value preserves the position sign. Gross
delta-adjusted exposure sums absolute position delta times signed quantity,
multiplier and underlying spot; net exposure preserves sign; absolute net is
the absolute value of the net sum. Theta and vega retain the convention and
time units of the caller-supplied Greeks. Drawdown percentage is calculated
from supplied current and peak equity as `(peak-current)/peak*100`; it is not
observed account drawdown.

Each metric has required/available counts and sorted missing item IDs (equity
field names for drawdown). Nil or omitted mark, spot, Greek, or equity inputs
remain unavailable and never become zero. A metric value is nil if any
required input is absent. An explicit empty positions array is a complete zero
position snapshot; missing or null `positions` is invalid. Limit values are
optional, where nil means not configured and numeric zero is a real configured
limit. Statuses are informational comparisons only.

The API accepts at most 1,000 positions; IDs are at most 128 UTF-8 bytes and
underlying labels at most 64, nonempty, without surrounding whitespace or
control characters. Quantity is a nonzero integer in `[-10000, 10000]`, and
multiplier is an integer in `[1, 10000]`. Mark is `[0, 1e6]` USD/share; spot is
`[0.01, 1e6]` USD/share; each Greek is finite in `[-1e6, 1e6]` using the
caller's units. Equity is finite with absolute value at most `1e15`; supplied
peak must be positive and current may not exceed peak. Exposure limits are
`[0, 1e24]` USD; drawdown limits are `[0, 10000]` percent. The calculation
uses float64, not exact-decimal accounting. Deterministic aggregation sorts
positions by unique ID before compensated summation, reducing loss of small net
exposures when large signed contributions cancel. CLI JSON rejects unknown or
duplicate object keys, invalid UTF-8, malformed/trailing values, and files over
1 MiB.
On Linux, inputs must be regular files. It emits one JSON report only after
complete validation and uses fixed non-sensitive error categories. A single
final stdout write is attempted; a short or failed write returns an error and
may leave an incomplete prefix.

## Changed files and verification

Implementation files:

- `pkg/risk/portfolio_report.go` and `pkg/risk/portfolio_report_test.go`
- `cmd/gelt/risk_report.go`, `cmd/gelt/risk_report_test.go`,
  `cmd/gelt/main.go`, and `cmd/gelt/offline_help.go`
- `pkg/risk/README.md` and `cmd/gelt/README.md`
- `docs/specs/M20-Portfolio-Greeks-Read-Only-Risk-Report.md`: Round 2 numeric
  audit update

Tests cover signed call/put Greek aggregation, gross/net/absolute exposure,
small residuals after large signed cancellation, drawdown, exact threshold
comparisons, metric-specific missing data, unavailable limit states, empty
portfolios, validation boundaries, input immutability, permutation stability,
concurrent deterministic calls, CLI JSON and help, strict parser behavior,
file/resource failures, and output failure.

## Verification evidence

The M20 candidate passed on Linux with Go 1.26.1:

| Command | Result |
| --- | --- |
| `GOTOOLCHAIN=go1.26.1 go build ./...` | PASS |
| `GOTOOLCHAIN=go1.26.1 go test -race ./...` | PASS, all packages |
| `GOTOOLCHAIN=go1.26.1 go vet ./...` | PASS |
| `git diff --check` | PASS |

The repository's existing offline V2 checks were also exercised with Node
22.22.1/npm 10.9.4 and an ext4 test temp directory (the host's `/tmp` is tmpfs,
which the V2 storage tests intentionally reject): `npm ci` passed; server tests
passed 18/18; worker/web Vitest passed 2,209 tests with 28 expected skips using
four workers; the Node script suite passed 59/59; V2 production build and
offline smoke passed. One default-parallel V2 run had one five-second timeout;
the same case passed alone in 3.2 seconds and the four-worker suite passed
without changing test deadlines. The separate import-manifest verifier reports
a pre-existing path-set mismatch on unchanged tracked `v2/AGENTS.md` (586
checkout paths versus 585 manifest paths); M20 does not modify V2 files.

The existing scientific reference gate passed with CPython 3.12.14 and uv
0.12.19: `pytest` passed 97 tests and `verify.py` passed all 18 comparisons.
Its generated evidence SHA-256 was
`c7c0b2912033ba344133087a9243d1c7acb40dfdac95e2519f776fa63d47b1dc`.

Independent source review and exact-head hosted CI are separate release gates
and are not implied by these local checks.

Round 2's numeric audit added a regression for a one-dollar net exposure
between equal large signed exposures. Before the fix, the test failed with a
reported net exposure of zero and the zero limit was incorrectly labeled
within limit. On Linux with Go 1.26.1, the focused regression,
`go test ./... -count=1`, `go test -race ./... -count=1`, `go build ./...`,
`go vet ./...`, and `git diff --check` passed after compensated summation was
added.
