---
ticket: FLEET-621
base: c74769bbe2c738aee34b4edb3860ce4a41b66f8f
scope: offline architecture tests
activation: false
---

# Rule 17 retry logging

FLEET-610 checked the location of an unproven send. A stable key now
isolates the log check. The original checker returned no finding for the
synthetic Authorization read. The updated checker reports one
`unredacted sensitive retry log` at the call. Removing the stable key
adds a separate finding at the send.

## Changed files and limits

- `test/archcheck/retry_test.go` checks direct log, slog and fmt output
  calls in loops containing Do, RoundTrip, Post or PostForm. It recognizes
  constant sensitive header names in Get, Values and index expressions,
  common token and secret identifiers, and simple local copies. A
  notify.Redact call protects only its own argument subtree.
- `test/archcheck/negative_test.go` pairs eleven raw cases with clean
  controls, including literal markers, local redactions and Retry-After.
  It also checks function-level redaction, an unrelated loop and separate
  send and log diagnostics.
  The fixtures are parsed in memory and never executed.
- `docs/specs/archcheck-rule17-redaction.md` records the check and evidence.

This is a source-order heuristic. A direct overwrite with a redacted
marker or notify.Redact in the declaring block clears a raw local value.
A conditional overwrite alone leaves the finding in place. Dynamic header names, arbitrary logger wrappers and data flow
across functions are outside the check. Production code is unchanged.

## Evidence

`go test -p 2 -v -count=1 ./test/archcheck/...` passed in 0.307 s
(Go package time). All 15 Rule 17 subtests passed. TestArchitecture
reported M1=0, W=0 and 17=0. Reachability stayed at 35/47 packages,
with 12 existing islands and zero new ones. The production Go sources
on origin/master at `e4e62e8a571eb898eabcf0f70611aad99d42989e` matched
the pinned base. Only tests and specs differed.

## Owner-authorized assignment correction

The follow-up to `6bc67e2318efd596d897d0b8ba71c380587c2f02` associates
each local with its declaration block by AST identity. A nested conditional
write cannot clear an outer classification. A compound assignment retains
the previous contribution. Parallel assignments read all source
classifications before applying destination updates.

Eight additional `TestRetryAssignmentState` cases use only parsed variables
and an observation point. Four failed on the previous checker. All eight
and the 15 existing Rule 17 subtests passed after correction.
`go test -p 2 -v -count=1 ./test/archcheck/...` reported 0.300 s package
time, M1=0, W=0, 17=0 and zero new islands. The package race run, vet and
new-issue lint passed. No runtime or production changes were required.
