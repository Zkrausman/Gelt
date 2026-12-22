---
ticket: FLEET-618
title: Offline CLI exit codes and output streams
scope: Tier 1 synthetic CLI fixtures
activation: false
status: draft
---

# CLI edge tests

Three new top-level tests run the existing command entry points in child
test processes. The 13 named subtests use temporary files and the pinned
synthetic replay tape. No production command or existing test changed.

| New test file | Cases | Observed contract |
| --- | ---: | --- |
| `cmd/gelt-lifecycle/edge_test.go` | 5 | An unknown digest flag, unsupported period, missing required policy or corrupt store exits 1 with a JSON error on stdout. A missing optional fleet export is unavailable. The weekly digest excludes the start and includes the end. |
| `cmd/gelt-qualify/edge_test.go` | 4 | A missing candidate packet exits 2 with stderr only. A malformed packet exits 1 with a NOT_PROVED receipt on stdout. Missing and malformed dossier manifests exit 1 with MISSING_EVIDENCE and FAIL respectively, with quiet stderr. |
| `cmd/gelt-shadow-fleet/edge_test.go` | 4 | Unknown operations, missing directories, a file used as a directory and malformed manifests exit 1 with empty stdout and no remaining scratch files. Each malformed file produces a quarantine diagnostic before the final error on stderr. |

The digest and both unsuccessful dossiers must repeat byte-for-byte as
JSON. Their Markdown modes must match the embedded Markdown exactly.
This note, `docs/specs/cli-edge-tests.md`, is the fourth changed file.

## Verification

Go 1.26.12 on Linux, base `de2411a`, with the linked-worktree Go settings
and two workers. All three checks passed.

- `go test -p 2 -count=1 -v -run '^Test(Lifecycle|Qualify|Operator)Edges$' ./cmd/gelt-lifecycle/... ./cmd/gelt-qualify/... ./cmd/gelt-shadow-fleet/...` ran all three new tests and 13 subtests.
- `go test -p 2 -race -count=1 ./cmd/gelt-lifecycle/... ./cmd/gelt-qualify/... ./cmd/gelt-shadow-fleet/...` passed in 4.800s, 7.318s and 24.282s per package respectively.
- `go test -p 2 -v -count=1 ./test/archcheck/...` reported M1=0, W=0, 17=0 and zero new islands. M2=5 and L=1 remain.
