---
ticket: FLEET-809
issue: 631
scope: Batch 39 pre-cutoff screen and repository-only forward shadow companion
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 39 protocol

Freeze these four rules before opening prices. Change only ETF-to-ETF
rotation in the frozen lowvol-capped-core InvVol lead.

| ID | Completed ETF sessions since entry | Minimum score improvement |
|---|---:|---:|
| baseline_1d | 1 | 0% |
| min_hold_5d | 5 | 0% |
| score_margin_25pct | 1 | 25% |
| min_hold_5d_margin_25pct | 5 | 25% |

Rank on completed closes with the existing 120-session gain squared
over 20-return variance and alphabetical ties. Compare the scores
directly, including equality at 1.25 times the incumbent score.
Count from actual fills. A resize does not restart the holding period.
Cash signals exit immediately. A failed SPY 200-session gate on the
winner goes to cash. A vetoed incumbent cannot be retained against an
eligible challenger. The shared post-cost $425 or 15% drawdown latch
takes precedence, with liquidation at the next available open and no
reentry. Close on the last observation. Keep the $225 ETF budget
ceiling, $50 reserve, signed variance 28, VolCap and InvVol 20 unchanged.

Reset $500 per window, venue, rule and stress. In calendar 2022 trade
only ETFs, leaving $275 idle. Use earlier sessions for warmup only.
For 2023-03-05 through 2025-09-10 replay Coinbase and Alpaca separately.
Multiply the existing 5 bp ETF and 25 bp crypto per-side rates by 1, 2
and 3. Report both changes of holding including cash and direct ETF
rotations. Measure ETF fees on every side. Compute net and maximum
drawdown on the total account. Use Batch 38 Calmar (one year or 921/365
years, annual growth truncated to 30 decimal places for fractional
powers, null at zero drawdown). Subtract matched controls before display.

## Files and constraints

- `internal/barbell500/etf_hysteresis.go` and its test contain the four
  rules, full-size replay, parity guard and exact differences.
- `cmd/gelt-shadow-fleet/{operator,etf_hysteresis}.go` and their tests
  isolate the operation, reject extra flags and exercise the CLI.
- `ops/fleet/systemd/{gelt-shadow-barbell,gelt-barbell-lifecycle}.service`
  add fixed and inverse companion receipts and separate daily evaluation.
  Preserve default flags, output names, isolation and private replacements.
- `ops/fleet/{healthcheck,options_audit_health}.py` pin the templates.
  The latter checks companion hashes, generation and caps alongside v1.
  `test_barbell_healthcheck.py` and `test_capped_core_companion.py` in
  the same directory exercise shell expansion and publication failures.
- This spec and `docs/research/batch39-etf-hysteresis.{md,json}` record
  the protocol and results. No fitting, qualification, deployment,
  activation, broker access, credentials, spend or host changes.

## Reproduction and verification

Commit `e89664677db4cb5d75895d9283d8b6e5a97c29c2` froze the rules,
CLI, templates and tests before data access. Use only these literal
children of the local Gelt datalake. Never enumerate the parent.
Follow [Batch 34 staging](FLEET-776.md#reproduction) using Batch 11
`inputs()` and `research.factory.ledger.encode`. Verify all three headers
before payload access, then check provenance, SHA-256, locked route,
alignment and the exclusive cutoff 1757548800. The maximum timestamp in
all three exports was 1757462400. The 1,288-session macro file includes
251 ETF opens in 2022. Each venue contains 921 daily opens.

| Private root | Manifest SHA-256 | Batch 11 canonical export SHA-256 |
|---|---|---|
| trainval-macro-etf-6-1d | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` | `f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d` |
| trainval-coinbase-1d-pre20250911 | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` | `02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d` |
| trainval-alpaca-1d-pre20250911 | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` | `f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684` |

Use umask 077, `work=$(mktemp -d /tmp/gelt-trainval-XXXXXXXX)` and
single-link 0600 files. From the verified in-memory objects, emit compact
UTF-8 JSON with keys in order `tier3_locked,route,source,sessions,bars`,
alphabetically sorted symbols, no whitespace and no trailing LF. Name
each file `<source>-<sha256>.json`. These are the same objects in
calendar-first order. The three full-file hashes appear below. Run
from the checkout root under the shared heavy-test lock.

The operation rejects generic names before opening the directory.
Files must match the complete ordered set of pinned names and sizes.
It authenticates all three prefixes through the opening `"bars":` key
before reading any price data. Each prefix includes the complete UTC
calendar. The full digest must match before decoding each payload.
The decoder separately rejects any bar on or after 2025-09-11. Only
a second fixed set of hashes for the synthetic weekend test is accepted.

```sh
export GOMAXPROCS=2 GOFLAGS=-buildvcs=false GOTOOLCHAIN=go1.26.12
export GOTMPDIR="$HOME/.cache/gotmp" GOPROXY=off GOWORK=off
go build -p 2 -o "$work/gelt-shadow-fleet" ./cmd/gelt-shadow-fleet
"$work/gelt-shadow-fleet" -op screen-etf-hysteresis \
  -etf-tape "$work/macro-c2a4cba65ab0550b518ba29826e198e04419bd91fa3ef62da296d7cd28ceb889.json" \
  -coinbase-crypto-tape "$work/coinbase-4bf955cc65c3ad0cd3c8f3d3f793f33055357cf914f803e8d0eac7d2420954e1.json" \
  -alpaca-crypto-tape "$work/alpaca-903f12c98274ac1027fcbd6c9f302bf6fff476e11753ef80577f881718dd61ed.json" > "$work/report.json"
cmp "$work/report.json" docs/research/batch39-etf-hysteresis.json
```

The forward service SHA-256 is
`947c8e36397a77b439b8efdec59f32773a8d812cb3cff5ac57427ffe69702f16`.
The lifecycle service SHA-256 is
`b83b0a462589c8366e467acd2ded81479f0c19155edb888ec27d595f5566ec1c`.
Only the forward pin changed in the 1,000-line healthcheck. Legacy
v1-only trees retain their checks. Once any companion artifact exists,
both lifecycle reports must bind to all four private receipt bytes,
the same daily inputs and matching history. The Go evaluator verifies
each strategy by replay. Replacement is atomic per report. A failure
can leave a mixed generation, which fails health validation.

## Evidence

The [36-row report](../research/batch39-etf-hysteresis.json) is 100,202
bytes with LF, SHA-256
`736ca5d28fd59e6b2a709e4ef56cadf64a92eb18976dcb302e1db8def5b8b8d7`.
The [comparison table](../research/batch39-etf-hysteresis.md) rounds
only for display. The operation refuses output on any baseline mismatch
against the frozen bear and combined paths for final equity, max DD,
stress tier, latch, breach and liquidation dates, dust, both books'
switches, sides or fees.

An independent Python Fraction check compared all nine controls with
the capped InvVol factor in [Batch 35](../research/batch35-capped-core-ablation-and-plateau.json).
Final equity, ETF switches, ETF fees, net, max DD and trips agreed
exactly. All 36 difference vectors matched rational subtraction.
Recomputing annual growth at 90 decimal digits and flooring to 30 places
for Train+Val reproduced every Calmar ratio exactly.

The requested Go race suites passed for barbell500, gelt-shadow-fleet
and archcheck. The synthetic cases cover the fifth ETF session, exact
score equality, forced exits and delayed settlement after a breach,
plus all three inputs' cutoff, lock and identity refusals. All 92 fleet
Python tests and 24 compiled template checks passed. The latter used
the disposable clock overlay from test_fleet_ops.sh with both service
commands in scratch directories, without a service manager.

## Independent review correction

Review of `4409ec5f06e1da105744b8e41c30e4faa0ad29bd` identified a
generic staged filename reaching the decoder before authentication.
A harmless malformed header reproduced that behavior. The corrected
CLI rejected the same invocation at path validation with empty stdout.
Synthetic regression tests covered a bad prefix at the pinned size,
same-length price changes and rejection of a late liquidation date.
The new staged files decode to the same three Batch 11 objects. The
corrected replay matched the original receipt byte for byte after
replacing only the three input digests. No rule or metric changed.
