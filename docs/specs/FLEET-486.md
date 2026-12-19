---
type: Specification
title: FLEET-486 Offline release metadata verification
created: 2026-12-18
status: local-candidate
---

# Release metadata verification

The former Python helper ran a Go command that could write local tool
telemetry. Retire `scripts/gelt-verify-build`. Use a separately built,
reviewed Linux amd64 `cmd/gelt-verify-build` executable from trusted
custody. Building the reader and candidates is a separate preparation
step. For example, from the approved clean checkout, use the scoped
[FLEET-464](FLEET-464.md) Git environment and cached toolchain to build
the reader outside the checkout.

```sh
CGO_ENABLED=0 GOPROXY=off go build -trimpath -buildvcs=true -o "${OUT:?}/gelt-verify-build" ./cmd/gelt-verify-build
```

## Inspection contract

Set READER to an independently authenticated absolute reader path. In a
trusted clean environment, supply arguments from the reviewed manifest.
Do not derive expected values from the file under inspection.

```text
READER FULL_COMMIT GO_VERSION PROFILE BINARY SHA256 [UNIT_DIR SERVICE_SHA256 TIMER_SHA256 WATCH_SHA256]
```

Use a full 40-character lowercase merged commit, exact Go release
(e.g. go1.26.12), and lowercase SHA-256 values. Only `crypto-shadow`
requires and accepts the four final arguments, in order for
`gelt-crypto-shadow.service`, `gelt-crypto-shadow.timer` and
`gelt-crypto-shadow-watch.service`. Other profiles are `attended`,
`crypto-observer-operator`, `ai-stage1` and `ai-stage1-prepare`.
The last requires the sole tag `gelt_stage1_offline_prepare`.
The other profiles require no tags.

Read each regular file once, refuse final symlinks, cap the snapshot at
256 MiB per executable and 1 MiB per unit, and recheck device, inode,
size, mtime and ctime before issuing a receipt. Maintain exclusive custody
through use. Hash and parse the same binary snapshot with debug/buildinfo.
Require canonical inline Go ELF metadata, unique settings, expected command,
gc, Linux amd64, exact toolchain, Git revision, canonical UTC VCS time and
`vcs.modified=false`. Unsupported formats fail closed. The reader has
no subprocess, network, installation or settings path.

Require exit 0 and one matching receipt with all pins. Repeat at each
destination with the same pins before acceptance. Rejection exits 1 with
only `gelt-verify-build: verification failed` on stderr. Missing reader,
unexpected output or side effects, and any failure block acceptance.
No fallback. Existing loss-of-evidence rules apply. The historical
telemetry finding alone does not halt a separately verified soak.

## Local evidence and limits

`scripts/test_gelt_verify_build.py` builds disposable candidates, then
runs the actual reader under Bubblewrap with a read-only filesystem,
isolated network, empty tool search path and strace. Run
`python3 -B scripts/test_gelt_verify_build.py -v` on Linux with those
tools available. Fixtures check success, changed destination bytes, each
unit, wrong pins and nested revision, dirty and missing stamps, duplicate
and malformed settings, missing reader, non-Go and truncated input.
`cmd/gelt-verify-build/main_linux_test.go` checks same-byte inode
substitution. The release steps in `deploy/crypto-shadow-operations.md`,
`docs/specs/FLEET-464.md` and `docs/specs/FLEET-474.md` now point to
the prebuilt reader.

Initial functional and adversarial review found no blocker or high issue.
A matching-digest single-digit hour reproduced a permissive timestamp
parse. Require an exact UTC round trip. The initial four process tests,
replacement race test, full Go race suite, vet, build, patch lint and
cached December 14 vulnerability scan passed on Linux. The reader
also accepted five clean local builds of #298 without executing them.
Those local digests are compatibility evidence only. No operator
manifest, installation, active service, billing or release readiness was
verified. Final review and rerun receipts are tracked separately.
