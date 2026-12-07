---
type: Specification
title: Offline options replay regression suite
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

## Scope and provenance

This change adds a standalone deterministic regression suite for existing
offline pricing, supplied-position analytics, descriptive risk reporting, and
expiration-payoff functions. The suite only uses fixed local JSON and pure Go
APIs. It makes no market-data or broker calls, reads no credentials, and adds
no strategy, recommendation, order, or execution path.

The repository had no SPY options-chain capture with verified public
redistribution rights. The committed fixture is explicitly labeled
`representative_synthetic` / `not_applicable_constructed`; its prices,
timestamps, positions, risk limits, and quote/trade observations are
fictional test values. It is not provider data or a licensed market-data
artifact. The suite separately accepts an explicitly selected local recorded
capture with `local_recorded_capture` / `local_only_not_reviewed` provenance;
that file is not committed or treated as public evidence.

## Implemented regression behavior

The constructed SPY fixture covers a deliberately wide quote, a stale trade,
and a missing bid alongside a recent trade. Tests assert stable model price,
delta, gamma, vega, IV and put/call parity values; quote-midpoint marking;
descriptive supplied-position risk coverage and limit status; and the maximum
profit, maximum loss, breakeven, and sample expiration values for a two-leg
call vertical. Incomplete-position inputs deterministically fail closed in
the portfolio analytics API and remain unavailable in risk calculations
rather than becoming zero. Repeated output bytes are compared for identical
inputs.

Fixture parsing rejects duplicate keys, unknown or case-mismatched field
names, truncated input, missing required fields, invalid timestamps/symbols/
numbers, and files over 4 MiB. Local recorded-capture paths must be clean and
absolute; Linux opens each component by descriptor with `O_NOFOLLOW`,
rejecting symlinks and non-regular files without a path-check/open race. The
final inode is first opened with `O_PATH` and checked before any data read,
which rejects FIFOs and special files without blocking. The verified inode is read through
`/proc/self/fd`; if procfs is unavailable, the optional reader fails closed.
Other platforms fail closed for optional local captures. The five-minute
stale-trade threshold is only a sentinel boundary for this synthetic test, not
a market freshness rule.

## Changed files and verification

- `pkg/options/replay/testdata/representative-spy-option-chain.synthetic.json.fixture`:
  fixed fictional fixture with explicit synthetic provenance.
- `pkg/options/replay/replay_test.go`: bounded strict fixture parser, local
  capture path checks, and regression tests around existing pure APIs.
- `pkg/options/replay/open_nofollow_linux_test.go` and
  `pkg/options/replay/open_nofollow_other_test.go`: Linux descriptor-relative
  no-follow traversal and fail-closed platform fallback.
- `pkg/options/replay/README.md`: provenance, scope, and offline run notes.
- This specification.

Local verification on Linux candidate `66855a0` passed:

- `/usr/bin/go test ./pkg/options/replay -run 'TestReplayFixtureRejectsMalformedDuplicateUnknownAndOversizedInputs' -count=1`
- `/usr/bin/go test ./pkg/options/replay -run 'TestLocalCapture' -count=1`
- `/usr/bin/go test ./pkg/options/replay`
- `/usr/bin/go test ./...`
- `/usr/bin/go test -race ./...`
- `/usr/bin/go vet ./...`
- `/usr/bin/go build ./...`
- `git diff --check 60a90ce287d016239a4554b067cb08dd94bad7bd 66855a0`

The GitHub code review for `447e594` found that the oversized-file test
skipped because truncation does not create a file. The test now creates the
regular file before truncating it, and treats either setup error as a test
failure. On `58d3ac4`, `/usr/bin/go test ./pkg/options/replay -run
TestLocalCaptureRejectsOversizedFile -count=1 -v` passed and displayed the
test as `PASS`. Fresh functional and adversarial delta reviews confirmed the
fix. The full repository gates will be rerun after final review of this head.

Initial independent functional and adversarial reviews found two medium
issues: a path-check/open symlink race and a FIFO open that could block before
type validation. The fixes are in `fdd23a6` and `fec0253`; fresh functional
and adversarial remediation reviews confirmed each fix and reported no
blocker/high finding. The complete review at `e95eef7` found a low/medium
schema strictness gap because Go accepts case-folded JSON field names; the
fix at `66855a0` enforces exact tag spelling and adds alternate-case rejection
cases. Fresh functional and adversarial delta reviews confirmed this fix with
no blocker/high finding. The review-found skipped oversize regression was
fixed at `58d3ac4`, and fresh functional and adversarial delta reviews
confirmed that it now exercises the limit. The final complete review and
exact-head hosted CI are recorded with the PR. No new dependencies are
introduced.

## Remaining limits

The suite is not a provider-conformance test and does not prove real quote
freshness, market-data rights, account state, strategy performance, executable
prices, or operational behavior. No actual recorded capture was supplied.
The local-capture path is optional and remains local-only unless separately
reviewed for redistribution rights.
