---
type: completion_report
title: Supplied causal CSV input diagnostics
---

# Supplied causal CSV input diagnostics

`gelt diagnose-causal-csv <DataFile.csv>` checks one explicitly supplied file
through the existing regular-descriptor admission and bounded CSV parser, closes
it once, then checks complete common bar-domain admission. It does not construct
an engine, resolve a strategy/symbol, interpret money or costs, select a scoring
window, replay, acquire input, modify input or initialize configured services.
A valid single row can pass; success establishes only unqualified input syntax
and common domain admission, with no source, warmup or operating qualification.

The existing parser signature and its directly comparable `causalCSVError`
constants are retained. A single detailed syntax primitive supplies fixed
reasons/physical coordinates to the new command and projects its code to the
old parser. Accepted/rejected bytes, LF/CRLF behavior, final-ending handling,
float64 conversion, resource bounds and stage precedence remain unchanged.

`backtest.DiagnoseCausalBars([]OHLCV) *CausalInputIssue` independently exposes the
same pure domain primitive used by `causalValidateBars`. It returns nil for
admitted input, otherwise only fixed Code/BarIndex/Field/Reason. BarIndex is
zero-based or -1 for whole-input failure. The caller owns immutable access
during the call; there is no snapshot/concurrency guarantee. The old
`CausalError`, result/error schemas and admission code/index stay unchanged.

Domain predicate order is empty input, over-10000 input, then each original row:
Timestamp range, strict increase, Open/High/Low/Close ranges, Volume range and
combined OHLC geometry. Timestamp is 1..253402300799; finite prices are
0.01..1000000 and finite Volume 0..1e12. Geometry failures use field `OHLC`
without assigning a culprit price. All rows are admitted before any future
window selection. The one-operand form selects no window.

## Opt-in window preflight

`gelt diagnose-causal-csv <CSV> --window <StartInclusiveUnix> <EndExclusiveUnix>`
uses the existing bounded CSV admission, parse, and close path. Every supplied
row must pass syntax and bar-domain checks, including rows outside the window.
The original one-operand text, usage, and exit behavior are preserved.

The preflight uses the existing canonical unsigned Unix operands and the same
exact selectors as replay. START must match a row. END is an exclusive row
timestamp or the final timestamp plus one. A valid nonempty interval reports
the scored row count and independent 20- and 50-row warmup eligibility. Either
warmup result can be `insufficient` on a successful interval check.

After complete CSV validation, malformed operands or an invalid interval
produce `diagnose-causal-csv: invalid_window line=none field=none reason=invalid_window`.
Existing read, close, cancellation and output-failure behavior applies. Output
remains bounded to 512 UTF-8 bytes with one write attempt. The preflight only
reports CSV, interval and warmup evidence. It never constructs an evaluator or
engine or reads configuration. Source authenticity, symbol, costs, strategy
and operating admission remain outside the check.

### Window preflight delivery evidence

`cmd/gelt/diagnose_causal_csv.go` adds the opt-in form and shares the original
input lifecycle. `pkg/backtest/causal_window_preflight.go` reads interval and
warmup metadata from the existing selectors. The focused CLI test, CLI README
and this specification cover the new form and original output compatibility.

Working verification on `3ae95eba281879a6c817d7c3a6b9a2a060ad83ac` passed
13 focused tests and 41 subtests, Go build and vet, and Go race tests across
25 packages. Linux V2 worker/web passed 2,052 tests with 28 skipped. The 77
server and script tests, import inventory, build, and offline and protected
HTTP smoke checks passed. Scientific verification passed 97 source tests,
97 extracted-package tests, 18 reference checks and 27 parity cases.

Both independent working reviews reported no blocker or high-severity finding.
The spec now distinguishes one-operand success from the window report and
the empty stdout of pre-output failures from a partial success write. Final
review and exact-head verification of this closeout remain pending.

## Opt-in observed timestamp spacing

`gelt diagnose-causal-csv <CSV> --spacing` admits the complete CSV and closes
its descriptor through the shared diagnostic path. After all rows pass, one
pass over adjacent timestamps yields the observed extrema in seconds. For
three admitted timestamps spaced 60 and 240 seconds apart, stdout is exactly:

```text
Causal CSV timestamp spacing: observed
Data rows: 3
Intervals: 2
Minimum interval seconds: 60
Maximum interval seconds: 240
Scope: observed spacing in the supplied file only.
```

One row reports zero intervals and `unavailable` for both extrema. A validation
failure after a valid prefix prevents the report from being written. Existing
bounded diagnostics, cancellation and single-attempt output apply, with the
same 512-byte cap.
Interpret spacing as elapsed seconds in this file. Expected cadence, missing
bars, and market-session coverage require separate evidence. The one-operand
and window forms and their help text retain their existing bytes.

### Observed spacing delivery evidence

`cmd/gelt/diagnose_causal_csv.go` adds the opt-in report to the shared
diagnostic lifecycle. The focused spacing tests, CLI README and this
specification cover exact report bytes and existing diagnostic compatibility.

Working verification on `dfbf7de16510f101dbcab433711d777aae210988` passed
17 focused tests and 52 subtests, Go build and vet, and Go race tests across
25 packages. Linux V2 worker/web passed 2,052 tests with 28 skipped. The 77
server and script tests, import inventory, build, and offline and protected
HTTP smoke checks passed. Scientific verification passed 97 source tests,
97 extracted-package tests, 18 reference checks and 27 parity cases.

Independent functional and critical working reviews reported no blocker or
high-severity finding. Final reviews and exact-head verification of this
closeout remain pending.

## Text and failure precedence

Wrong arity emits fixed usage plus invalid_arguments in one stderr attempt,
without opening. Correct arity with an already canceled context returns canceled
before opening; nil context becomes Background. Max+1 bounded read/byte cap,
reader error, UTF-8, line/data count, then header/row syntax precede domain.
Within each row, field count and all canonical token checks in column order
precede Timestamp and float conversion. A conversion fault in an earlier row
still precedes a lexical fault in a later row. Parse failures precede close
failure; successful parse/close precedes cancellation, domain and final
cancellation checks. Context cannot interrupt a blocked read or set an I/O SLA.

A failure detected before the success write exits 1 with empty stdout and
attempts one fixed diagnostic on stderr:

```text
diagnose-causal-csv: CODE line=LINE field=FIELD reason=REASON
```

Physical line 1 is the header; bar index 0 maps to line 2. Unlocated issues use
literal `none` for both line and field. The renderer validates closed compatible
code/reason/field combinations and bounded coordinates, with domain indices
checked against actual parsed length. Unknown or inconsistent issues produce
only `diagnose-causal-csv: diagnostic_unavailable`. No values, source rows,
headers, filenames, paths or reader/OS/conversion/writer errors are formatted.

One-operand success exits 0 with empty stderr and the exact three-line body:

```text
Causal CSV syntax/domain check: passed
Data rows: N
Scope: unqualified input only; symbol, costs, warmup, strategy and operating admission not checked.
```

Reports, including combined usage/error, are complete valid UTF-8 and at most
512 bytes before one write attempt. Nil/short/error stdout returns 1 and attempts
only `diagnose-causal-csv: output_error` once on stderr. Failed stderr is not
retried; an attempted success can have left a prefix. No atomic-output guarantee
or retained receipt is added.

Static chooser/global listings add the command. Existing help dispatch provides
`help diagnose-causal-csv` and sole `--help`/`-h` aliases. Its new detail documents
literal filenames as `./--help`/`./-h`. All nine older detail bodies and other
data/help grammars retain their bytes; established help uses its 16384-byte cap.
The operator skill adds a bounded recovery sentence with no operating authority.

## Changed files

- `cmd/gelt/backtest_causal.go`: one detailed parser plus old fixed-error wrapper.
- `cmd/gelt/diagnose_causal_csv.go`: file lifecycle, issue validation and reports.
- `cmd/gelt/diagnose_causal_csv_test.go`: coordinates, boundaries, precedence,
  compatibility, domain projection, cancellation and output/privacy assertions.
- `cmd/gelt/diagnose_causal_csv_linux_test.go`: FIFO/device children and admitted
  inode replacement, close ownership and unchanged owned bytes.
- `pkg/backtest/causal.go`, `causal_input.go` and `causal_input_test.go`: shared
  domain primitive, public issue/API and independent original-predicate oracle.
- `cmd/gelt/main.go` and `offline_help.go`: early offline dispatch/static discovery.
- `README.md`, `cmd/gelt/README.md`, `skills/gelt-operator/SKILL.md` and this
  specification: input-repair usage, scope and output behavior.

## Verification status

Two focused race checks passed for `./cmd/gelt ./pkg/backtest` with
`-run 'Test(DiagnoseCausal|BacktestCausalCSV|OfflineHelp|OfflineCSVFile|Causal.*Admission)' -count=1`.
The second pass included all final Go code/tests, with matching content hashes
before and after execution; only this verification prose changed afterward.
These are uncommitted working-source results. The tests cover physical first/
last-row coordinates, LF/CRLF/final endings, independent increasing-timestamp
byte-limit positives, stage precedence, fixed old parser errors, old detailed
help hashes, the frozen original domain predicate, nonfinite API boundaries,
combined geometry, descriptor ownership, canceled contexts and bounded writer
attempts. FIFO/device child processes settled with their expected complete
diagnostics; no watchdog expired. The complete-diff self-review and
`git diff --check` passed with only the listed files.

Parent-owned broad checks, independent/adversarial reviews, compiled main
integration and exact-final-source acceptance remain separate gates; none are
claimed by these working passes.

## Help wording clarification (2026-12-04)

The static diagnostic help now distinguishes identified one-based physical
locations from diagnostics without a particular cell, and the distinct
fixed output-write failure message. This is a wording-only correction in
cmd/gelt/offline_help.go; diagnostic formatting, input admission, parser,
execution and all other behavior are unchanged. A focused regression in
cmd/gelt/offline_help_test.go reproduced the three missing phrases on
baseline and passed with the correction under Go 1.26.1. The complete
offline-help suite passed; final review and release gates are separate.
The broad test identified the existing frozen diagnostic-help digest; only
that help-byte oracle was updated to the independently computed new digest.
The byte-exact check and the other help/behavior assertions remain intact.
