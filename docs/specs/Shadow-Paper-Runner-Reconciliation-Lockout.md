---
type: "Implementation specification"
title: "Shadow Paper Runner Reconciliation Lockout"
description: "A fixed-scenario subprocess regression for the paper-control unresolved-reconciliation clear gate."
ticket: "Luna K04 lockout sub-slice"
status: "candidate"
base_commit: "e31f44c8120e4a9f4c346f5f45fd95fa497b0efa"
timestamp: "2026-12-14"
---

# Shadow Paper Runner Reconciliation Lockout

## Behavior

The `PaperRunnerControl` file-backed state must retain an unhealthy
reconciliation lockout across a child process. The parent prepares a private,
synthetic temporary store and starts only the package test binary's fixed child
helper. The helper validates that fixture, attempts the single
`ClearPaperRunnerLockout` operation with an asserted no-open-orders
acknowledgment, and exits. The parent requires the child to report rejection,
then reloads the store and verifies the complete persisted state is unchanged.

The existing same-process test also checks that only a separately persisted
synthetic healthy reconciliation state permits an explicit lockout clear.

This is supporting evidence for the existing `pkg/shadow` paper-control record.
The child has one fixed scenario and uses only `NewStore`,
`LoadPaperRunnerControl`, and `ClearPaperRunnerLockout`; the test does not
dispatch arbitrary commands. It does not implement or complete the observer
K04/K05 stop/restart contract, prove a broker's open-order state, or qualify
unattended operation. It does not invoke the CLI paper runner, read credentials,
call a provider, or submit/cancel an order.

## Changed files

- `pkg/shadow/paper_runner_control_test.go`
- `docs/specs/Shadow-Paper-Runner-Reconciliation-Lockout.md`

## Verification evidence

### Prior merged paper-control candidate

The earlier same-process lockout test was implemented at code-only head
`8a209269a35493f6d3ed63b4edd7f69149785acb`, based on
`aa54d4d61947cf54f64e275ef78678598ccb67ce`, then documented in the approved
specification. Its recorded checks were:

- `GOTOOLCHAIN=go1.26.12 GOENV=off GOPROXY=off GOFLAGS= TMPDIR=/home/zack/.cache/dev-tmp/gelt-luna-focused-tmp GOTMPDIR=/home/zack/.cache/dev-tmp/gelt-luna-focused-tmp go test -race -p 1 -count=1 ./pkg/shadow` exited 0 (`ok gelt/pkg/shadow 16.511s`).
- `GOTOOLCHAIN=go1.26.12 GOENV=off GOPROXY=off GOFLAGS= go vet ./pkg/shadow` exited 0.
- `git diff --check` exited 0.

### Current subprocess candidate

The current candidate is based on master
`e31f44c8120e4a9f4c346f5f45fd95fa497b0efa`. After creating the private fixture
with `os.MkdirTemp(t.TempDir(), "fixture-")`, this focused race-enabled check
passed with Go 1.26.12. Prior draft head
`cb559385c2c3f1cfe190ac8d6a0d2c929ba011c1` failed hosted run `49199532430` at
lint: G204 on the child executable and G703 on child-environment fixture paths.
Intermediate head `e1b24f6572724873159b02e54b119077683cc579` cleared those
findings but failed hosted run `49200199176` on an unchecked `os.Root.Close`.
The current candidate resolves the executable with `os.Executable`, keeps its
test selector fixed, constrains fixture access through `os.Root` beneath the
temporary root, and checks the root close error.

```text
GOTOOLCHAIN=go1.26.12 GOENV=off GOPROXY=off GOFLAGS= TMPDIR=/home/zack/.cache/dev-tmp/gelt-luna-focused-tmp GOTMPDIR=/home/zack/.cache/dev-tmp/gelt-luna-focused-tmp go test -race -p 1 -count=1 ./pkg/shadow -run '^(TestPaperRunnerControlUnresolvedLockoutRejectsClearAcrossProcesses|TestPaperRunnerControlChildHelper|TestPaperRunnerControlLockoutCannotClearWhileReconciliationPendingAfterStoreReopen)$'
ok  	gelt/pkg/shadow 2.097s
```

The first attempt rejected the broader `t.TempDir()` directory because its
observed mode was `0775`; the corrected test creates a private `MkdirTemp`
child directory and passed on rerun. The exact final candidate SHA and hosted
check results are recorded in the draft PR description. No repository-wide
local race suite is scheduled for this slice.

The final candidate must receive fresh independent and adversarial review on
its complete diff. Broader CI is expected to run on that exact draft PR head;
neither the prior code-only test receipt nor any earlier master CI is inherited
as final-head CI evidence.
