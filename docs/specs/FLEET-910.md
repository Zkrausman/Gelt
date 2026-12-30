---
ticket: FLEET-910
issue: 817
base: b0c3f974e8c11ecd62c90bba4f98532bd5a4ab01
depends_on: FLEET-896
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# Offline vintage causality audit

Run the compiled Linux command without any input files.

```sh
stage=$(mktemp -d)
go build -buildvcs=false -o "$stage/gelt-books-fixture" ./cmd/gelt-books-fixture
"$stage/gelt-books-fixture" -op audit-vintage-causality
```

The operation generates 24 distinct synthetic JSON documents in memory
and calls [LoadCompositeVintage](FLEET-896.md) for each one. It accepts
no tape, path, clock override, provider or credential. The cutoff and later
timestamps below are invented invalid fields. No historical data is read.
Survey denominators and source provenance remain unverified.

Success prints one deterministic `gelt.vintage.causality.v1` JSON line.
Three positive controls must pass before any mutation earns credit. The
21 mutations comprise five exclusions at a decision and 16 whole-document
refusals. A score of 21/21 (100%) means every attempted leak was blocked.
The two lists distinguish a valid bundle with an unavailable value from
an invalid bundle. An unexpected selection, dropped publication, partial
result on refusal, unrelated error or rejected control exits 1 with a
diagnostic and no success receipt. Extra arguments also exit 1.

## Controls and decisions

At **2025-06-02 18:00:00 UTC**, the mixed control includes all of these
CFTC publications and ALFRED CPIAUCNS dates.

| Publication | Expected first decision |
| --- | --- |
| May 16 at 19:00 UTC | Older CFTC fallback, net share 0.2 |
| June 2 at 17:59:59 UTC | Selected CFTC share −1/3 |
| June 2 at 18:00:00 and 18:00:01 UTC | Both unavailable |
| May 12 | Selected CPI 300.0000000000000001 |
| June 2 and September 10 | Both unavailable, including the same-day print |

The two other controls retain only the first two CFTC reports or move
the May CPI print to June 1 in a two-print panel. June 1 selects 301.5.
A second survey at 2025-09-10T23:59:59.999999Z checks that the last
report and May CPI are available by then. The September 10 date-only
print still cannot enter. The audit checks full publication counts so
dropping later pre-cutoff rows cannot pass.

## Mutation catalog

| Cases | Required outcome |
| --- | --- |
| `cftc_at_decision`, `cftc_after_decision` | Moving the selected report to the tie or one second later in the two-report panel restores the May 16 share. |
| `cpi_same_day`, `cpi_next_day` | A June 2 or June 3 first print leaves the May 12 CPI selected. |
| `no_prior_releases` | Removing eligible rows leaves both clocks and values absent at the first decision. |
| `survey_at_cutoff`, `survey_after_cutoff`, `cftc_after_cutoff`, `cpi_at_cutoff` | Refuse the entire bundle at the exact exclusive cutoff or later, even for a row after the first decision. The survey tie differs from the last valid instant by one microsecond. |
| `survey_holdout`, `panel_holdout` | Refuse either materialization flag set to true. |
| `mixed_micro`, `unknown_contract`, `micro_size` | Refuse a late 133742 or unknown code, or a size other than 5 BTC for 133741. |
| `survey_negative_lag`, `cftc_negative_lag`, `cpi_negative_lag` | Refuse publication before observation in any series. |
| `duplicate_survey_quarter`, `duplicate_report`, `duplicate_cpi_vintage`, `cpi_revision` | Refuse repeated observations with later publication times and an explicit revision. |

## Files and verification

- `pkg/macro/vintage_causality_audit.go` builds and checks the cases using
  only the standard library and existing macro code.
- `pkg/macro/vintage_causality_audit_test.go` pins the catalog and exact
  values, checks distinct inputs and breaks each individual result in
  turn. It also tests an always-rejecting loader, partial results, read
  errors, missing coverage, CPI lookahead and an incorrect cutoff.
- `cmd/gelt-books-fixture/main_linux.go` dispatches the operation before
  fixture or manifest access. `vintage_causality_linux.go` validates the
  arguments and emits JSON. `vintage_causality_linux_test.go` covers
  deterministic output, argument refusal and real process exits.
- `docs/specs/FLEET-910.md` records the catalog and synthetic evidence.

Two regression loaders falsely asserted verified provenance in the survey
and panel results separately. Both originally earned 100%. The audit now
requires both nested evidence labels to match the unverified envelope
and rejects each false claim without a receipt.

Focused Go 1.26.12 non-race tests passed in 0.105 s for macro and 0.052 s
for the CLI. Three compiled runs with an empty environment and working
directory returned byte-identical receipts in under 20 ms each under a
two-second subprocess timeout. An extra argument returned 1 with empty
stdout. Compilation time is outside the audit budget.

```sh
go test -p 1 -count=1 -run '^TestVintageCausality' ./pkg/macro ./cmd/gelt-books-fixture
```

The separate delivery gates include the following checks.

```sh
go test -race ./pkg/macro ./cmd/gelt-books-fixture ./test/archcheck
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
