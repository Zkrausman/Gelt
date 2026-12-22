---
ticket: FLEET-610
title: Negative fixtures for architecture checks
scope: Tier 1 offline tests
activation: false
status: draft
---

# Architecture checks on synthetic Go source

`test/archcheck/negative_test.go` calls the existing in-memory `fixture`
helper. The scanner parses the snippets without executing them. The only
other change is this evidence file. All hosts and markers are invented.

Six paired cases each require exactly one finding at the expected source
expression with the expected rule and diagnostic. Each clean control must
produce zero findings.

| Rule | Violation | Clean control |
| --- | --- | --- |
| M1 | Floating fee in an exact book | Decimal fee |
| M2 | Float-derived argument to a typed Cmp method | Decimal argument |
| M2 | Float-derived signal field | Decimal field value |
| W | Raw decimal in an exported response field | WireDecimal |
| 17 | Empty idempotency key on a repeated POST | Stable nonempty key |
| L | Order path outside the broker package | Status path |

## Rule 17 coverage gap

The seventh subtest requires a Rule 17 diagnostic at the unproven send
even when the retry logs a raw synthetic header. Zero findings fail this
test. This checks retry enforcement only.

A separate diagnostic probe on the same checker kept the stable key and
changed only the log from a redacted literal to the raw X-Fixture-Marker
header. It produced **zero findings**. Replacing the key with an empty
string produced one finding at the send. The unchanged `scan.retries`
and `scan.proven` in `retry_test.go` do not inspect log redaction.
**Detection of unredacted retry logging remains unsupported.** Rule L
checks the order path independent of host.

## Evidence

On `4f4582e167a246fb8ea0c954a4df384985292749` with Go 1.26.12,
`go test -p 2 -v -count=1 ./test/archcheck/...` passed in **0.77 s wall**
with a warm build cache. Go reported **0.280 s** for the package.
All seven new subtests passed across 13 snippet evaluations with no skips.
All six clean controls returned zero findings.
The production scan retained five M2 findings and one L finding, with zero
M1, W or 17 findings. It reported 12 existing islands and zero new ones.
