---
ticket: FLEET-870
issue: https://github.com/Zkrausman/Gelt/issues/751
base: 925217814b99f6add4457ab7b98ca16e7b7599c4
scope: Offline daily-filter CLI consolidation
tier3_locked: true
holdout_accessed: false
---

# Shared daily manifest runner

## Freeze

The [Batch 50 ledger](../research/HYPOTHESIS_LEDGER.md#batch-50--btc-washout-sensitivity)
rejects a broad plateau around `btc_5`. Five of six neighbors passed the
descriptive screen. The four-bar exit lost on both venues at 2× and 3×
costs. Shared trades limit independence, and cumulative DSR remains
unknown. The series ended there. No further daily price-filter screens on
these 921 opens, selection or activation. The results remain
`NOT_QUALIFIED` and `ROUTE_SHADOW_ONLY`.

## Changes and compatibility

All Go files below live in `cmd/gelt-qualify/`. The existing command files
retain their specific screen and Markdown layout. `daily_manifest.go`
shares flag recognition, tape argument validation, typed execution, receipt
encoding and rational display formatting. Dispatch order in `main.go` is
unchanged. The dispatcher still intercepts malformed spellings before
legacy parsing, while the runner accepts only the original command and
each tape flag once with a nonempty value in any order, plus optional final
`-markdown`. Batch 45 retains its positional `-plateau` handling and Batch 47
diagnostic. Exit codes remain 0 on success and 2 on rejection or write error.

Physical line counts from `wc -l` include comments and blank lines.

| Production file | Before | After |
| --- | ---: | ---: |
| batch45_cmd.go | 227 | 170 |
| batch46_cmd.go | 123 | 80 |
| batch48_cmd.go | 131 | 88 |
| batch49_cmd.go | 125 | 82 |
| batch50_cmd.go | 112 | 80 |
| daily_manifest.go | 0 | 80 |
| **Total** | **718** | **580** |

Production code decreased by 138 lines (19.2%). The new
`daily_manifest_test.go` adds 99 lines, for a net reduction of 39 Go lines.
All existing test files are unchanged.

## Evidence

The six synthetic JSON digests were captured from the original writers
before extraction. They cover key ordering, HTML escaping, empty versus
null slices and the final newline. The compiled CLI checks compare exact
stderr, empty stdout and exit 2 using missing fixture paths. An injected
screen checks tape ordering, format selection and output failure without
running another price screen.

With Go 1.26.12, `go test -race -p 2 ./cmd/gelt-qualify ./test/archcheck`
passed both packages (86.042s and 6.527s), and
`go vet -p 2 ./cmd/gelt-qualify` exited 0. The committed diff guard and
hosted checks are tracked in the PR.
