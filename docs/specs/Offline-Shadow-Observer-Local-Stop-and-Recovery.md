---
title: Offline Shadow Observer Local Stop and Recovery
status: implementation-candidate
created: 2026-12-13
updated: 2026-12-13
---

# Offline Shadow Observer Local Stop and Recovery

## Purpose

Define the isolated fake-only K02 generation-fencing contract for a future
read-only shadow observer. This slice has no runner integration, persistence,
broker or provider access, order path, credential use, service activation, or
deployment.

## Implemented behavior

- A read receives the current process-local generation only while the control
  is active.
- Stop sets the stopped flag and advances the generation while holding the
  same mutex used by completion. It returns the committed generation as its
  acknowledgement.
- Completion compares its captured generation and publishes synthetic evidence
  in one critical section. A completion from an older generation, or any
  completion after stop, is rejected without publication.
- A completion presented with the stopped generation is rejected as well, so
  the stop latch is tested independently of the generation mismatch.
- Once stopped, new reads are rejected and late completion cannot clear the
  stopped state.
- The tests use an in-memory control and fixed synthetic strings. The fake read
  is held until after stop acknowledges, then released to prove that the late
  result is not published.

## Scope limits

- This is a process-local synchronization contract only. It does not prove
  persistence across restart, cross-process locking, durable stop/recovery,
  observer runner wiring, evidence storage, 24/7 supervision, or any provider
  or broker isolation property.
- No restart or resume operation is implemented. A new process receives a new
  in-memory control and is outside this contract.
- The package does not reuse paper-order runner or broker control code.

## Changed files

- `internal/observer/control.go`
- `internal/observer/control_test.go`
- `docs/specs/Offline-Shadow-Observer-Local-Stop-and-Recovery.md`

## Verification

- Go `go1.26.8 linux/amd64`: `go test -p 1 ./internal/observer` passed.
- Go `go1.26.8 linux/amd64`: `go test -race -p 1 ./internal/observer` passed.
- `go vet ./internal/observer`: passed.
- YAML frontmatter parsed successfully with Python PyYAML.
- `git diff --cached --check`: passed.
- Hosted broad CI is required on the exact PR head before merge.
- No local full-repository or full race suite was run for this slice.

## Review history

- The first candidate, `0bbdda20c72593b6f004ce614e60962ea079bbdf`, received
  blocker findings from both independent reviewers because its shared control
  used `sync.Mutex` instead of the repository-required `sync.RWMutex`. The
  independent reviewer also requested explicit regressions for generation
  advancement and mismatched-generation rejection. This revision uses
  `sync.RWMutex`, asserts both cases, and requires fresh exact-head reviews.
- Independent and adversarial reviews of the rebased candidate were CLEAN with
  no blocker/high findings. The adversarial review suggested one extra
  regression for a completion presenting the stopped generation; this revision
  adds that assertion and requires fresh exact-head reviews.
