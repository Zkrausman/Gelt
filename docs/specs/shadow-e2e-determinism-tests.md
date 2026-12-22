---
ticket: FLEET-611
base: 4f4582e167a246fb8ea0c954a4df384985292749
scope: Tier 1 offline synthetic replay tests
activation: false
---

# Shadow replay determinism and input rejection

`test/shadow_e2e/determinism_test.go` adds three Linux tests and four
named subtests. The package now has 11 top-level tests and four subtests.
Each run uses the existing offline transport guard and isolated replay
directories. The committed bars and manifests are read-only.

- `TestDeterministicSummaryBytes` runs the first five paired days twice.
  Day five reaches the first purchases. Each returned summary matches
  its published file and the two files match byte for byte. Numeric
  JSON values, including quoted decimals, must avoid exponent notation.
  The test pins BTC position, ETH dust and ETH net P&L at 18 places.
  Wall-clock diagnostics are outside the summary comparison.
- `TestFlatTapeNoFills` holds both prices constant across the same warmup.
  Each book retains 10,000 USD. All ten stored equity points have matching
  cash and equity. No fill rows exist. Hypothetical drift decisions are
  separate from executed fills.
- `TestRejectedReplayInputs` removes an interior pair, leaves an unpaired
  final bar, truncates the array or supplies malformed JSON. A missing
  day emits a feed-gap audit before database creation. The other three
  inputs fail before the replay directory is created. None returns a
  summary, console or states.

## Verification

```sh
go test -p 2 -race -count=1 ./test/shadow_e2e/...
go test -p 2 -count=1 -json ./test/shadow_e2e/...
go test -count=1 ./test/archcheck/...
```

The JSON run passed all 11 tests and four subtests. Verbose architecture
checks reported M1=0, W=0, 17=0 and no new islands (35/47 reachable,
12 existing). The compiled `gelt-shadow-fleet -mode replay -spine
-spine-summary` produced identical summaries from two fresh workspaces.
All four rejected inputs exited 1 with empty stdout and no published reports.

The unchanged package already exceeded the five-second race target on
this host (5.643s with Go 1.26.8 and 5.570s with Go 1.26.12).
On Go 1.26.12 the candidate passed in 5.937s with the requested settings,
so the standard run missed the time target. The three new tests alone
passed under race in 1.383s. Moving fixtures to system temp via
`-exec 'env -u GOTMPDIR'` gave 5.419s for the full package.

For comparison, setting only `GORACE=atexit_sleep_ms=0` to remove the
race detector's exit sleep gave 4.844s for the full package with the
original fixture location. Combining that setting with system temp gave
4.672s. Both diagnostic runs retained race instrumentation and all tests.
No runner or existing test settings changed in the repository.
