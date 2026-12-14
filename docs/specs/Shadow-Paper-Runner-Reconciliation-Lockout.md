---
type: "Implementation specification"
title: "Shadow Paper Runner Reconciliation Lockout"
description: "A narrow persisted-control test for K04's unresolved-reconciliation clear gate."
ticket: "Luna K04 lockout sub-slice"
status: "candidate"
base_commit: "aa54d4d61947cf54f64e275ef78678598ccb67ce"
prior_code_only_head: "8a209269a35493f6d3ed63b4edd7f69149785acb"
timestamp: "2026-12-14"
---

# Shadow Paper Runner Reconciliation Lockout

## Behavior

The `PaperRunnerControl` file-backed state must retain an unhealthy
reconciliation lockout across a fresh `Store` instance. `ClearPaperRunnerLockout`
must reject an asserted no-open-orders acknowledgment while reconciliation is
still pending and preserve the lockout reason, pending flag, and pending client
order ID. After a separately persisted synthetic healthy reconciliation state,
the lockout remains latched until the explicit clear operation succeeds.

This is a narrow K04 supporting test for the existing `pkg/shadow` control
record. Reopening `Store` in the same process is not a separate-process crash
test. It does not implement or complete the observer K04 stop/restart contract,
prove a broker's open-order state, or qualify unattended operation. The test
uses only a temporary synthetic file; it does not invoke the CLI paper runner,
read credentials, call a provider, or submit/cancel an order.

## Changed files

- `pkg/shadow/paper_runner_control_test.go`
- `docs/specs/Shadow-Paper-Runner-Reconciliation-Lockout.md`

## Verification evidence

### Prior code-only candidate

Before this specification was added, code-only head
`8a209269a35493f6d3ed63b4edd7f69149785acb` was based on
`aa54d4d61947cf54f64e275ef78678598ccb67ce`. On that head:

- `GOTOOLCHAIN=go1.26.12 GOENV=off GOPROXY=off GOFLAGS= TMPDIR=/home/zack/.cache/dev-tmp/gelt-luna-focused-tmp GOTMPDIR=/home/zack/.cache/dev-tmp/gelt-luna-focused-tmp go test -race -p 1 -count=1 ./pkg/shadow` exited 0 (`ok gelt/pkg/shadow 16.511s`).
- `GOTOOLCHAIN=go1.26.12 GOENV=off GOPROXY=off GOFLAGS= go vet ./pkg/shadow` exited 0.
- `git diff --check` exited 0.

### Final candidate including this specification

The final candidate is this specification plus the test at the draft PR's exact
head SHA. After adding this file, rerun the focused lockout test and document
the exact candidate SHA and hosted check results in the PR description. No
repository-wide local race suite is scheduled for this slice.

The final candidate must receive fresh independent and adversarial review on
its complete diff. Broader CI is expected to run on that exact draft PR head;
neither the prior code-only test receipt nor any earlier master CI is inherited
as final-head CI evidence.
