---
ticket: FLEET-896
issue: 799
base: a04e47589e825d27e28a38d6ecae76a02924ec33
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# Batch 21 composite vintage verification

Run `gelt-books-fixture --verify-composite-vintage FILE` on one local UTF-8
JSON object. The only keys are `sloos` and `vintage`. Their values are the
complete [survey v1 envelope](FLEET-882.md) and [normalized CFTC and ALFRED
bundle](FLEET-881.md), respectively. The latter may include both opens
panels. This preserves both input formats and checks each cutoff and
Boolean holdout declaration independently.

The file limit is 8 MiB and the survey object limit is 1 MiB. The existing
Linux vintage reader refuses sealed paths, cutoff or later dates, traversal,
links and nonregular files. Each object has exact, unique keys. All dates,
instants and opens must precede 2025-09-11 UTC. Both bundles must declare
that exact exclusive cutoff and `holdout_materialized: false`. A bad row
anywhere, including a late Micro contract, invalidates the entire input.
Every CFTC row requires standard Bitcoin code 133741 and size 5 BTC.
Invalid input exits 1 with a diagnostic on stderr and empty stdout.

## Reading the result

A valid input exits 0 with one deterministic `gelt.composite.vintage.v1`
JSON line. Test the threshold fields separately. Empty survey evidence
or insufficient episodes return false. Evidence stays `SUPPLIED_UNVERIFIED`,
`NOT_QUALIFIED`, `ROUTE_SHADOW_ONLY` and Tier 3 locked.

- `sloos.readings` lists initial surveys in strictly increasing observation
  quarters and publication instants. The publication must be strictly after
  UTC midnight on the observation date. An exact tie fails. A release
  one microsecond later or at 18:00 UTC that day passes this clock check.
  Counts are unsigned JSON integers of at most 18 digits. Each opposing
  pair must sum to at most the positive supplied respondent count.
- `T = 100 × (tightened − eased) / respondents` and
  `D = 100 × (stronger − weaker) / respondents` use exact `money.Decimal`
  values. Output strings preserve recurring values as reduced fractions.
  Survey v1 supplies only one count. Standards and demand questions may
  have different response totals. `question_denominators` remains
  `UNVERIFIED`. Neither question-specific counts nor first-publication
  provenance can be inferred from this schema.
- A veto requires both `T > 5` and `D < -5`. Only an observed non-veto
  ends a run. Gaps leave it intact. `sloos.episode_threshold_met` requires
  three or more starts including one **published** in 2022.
- `alignment` follows survey publication order. Each row includes the
  latest strictly earlier CFTC publication and net share and the latest
  CPIAUCNS first print with a strictly earlier UTC release date. Absent
  values and clocks are omitted. A date-only print cannot establish
  intraday availability. `vintage` gives full quarterly coverage separately.
- `aligned_episode_threshold_met` applies the same count and year test to
  episode starts with both prior releases. A later aligned continuation
  cannot replace an unaligned start. This measures availability only.
  It establishes neither freshness nor completeness.

## Synthetic reproduction

From the checkout root, combine the existing invented fixtures.

```sh
stage=$(mktemp -d)
python3 -B - <<'PY' > "$stage/composite.json"
from research.datalake.test_sloos_vintage import fixture, encode
from research.datalake.test_vintage_eval_cli import fixture as vintage
import sys
sys.stdout.buffer.write(encode(dict(sloos=fixture(), vintage=vintage())))
PY
go build -o "$stage/gelt-books-fixture" ./cmd/gelt-books-fixture
"$stage/gelt-books-fixture" --verify-composite-vintage "$stage/composite.json"
```

The compiled command matched Python's exact survey ratios, vetoes and
three starts across six readings. Zero starts had prior values from both
series. With the invented CLI panels dated in 2020 all three aligned.
Repeated runs produced identical bytes. Removing both non-vetoes and
keeping three separated vetoes gave one episode. Switching the second
CFTC row to 133742 or setting the final survey to the cutoff returned 1
without partial coverage. No source download, historical input, account,
order, credential or spend was involved.

## Files and checks

- `pkg/macro/sloos_vintage.go` and `pkg/macro/sloos_vintage_test.go` implement
  and exercise validation, exact indices, episode counting and alignment.
- `cmd/gelt-books-fixture/main_linux.go`, `composite_vintage_linux.go` and
  `composite_vintage_linux_test.go` dispatch and test the isolated file
  mode, including process exit codes.
- `docs/specs/FLEET-896.md` records the input contract and synthetic checks.

Go 1.26.12 focused non-race tests passed in 0.041 s for macro and 0.031 s
for the CLI. All 11 Python survey tests passed.

```sh
go test -p 1 -count=1 -run '^Test(SLOOS|CompositeVintage|Vintage)' ./pkg/macro ./cmd/gelt-books-fixture
python3 -B -m unittest research.datalake.test_sloos_vintage
```

Additional delivery checks include the race and committed-diff gates.

```sh
go test -race ./pkg/macro/... ./cmd/gelt-books-fixture/... ./test/archcheck/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
