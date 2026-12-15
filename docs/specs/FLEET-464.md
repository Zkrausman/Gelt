---
type: Specification
title: FLEET-464 Go build provenance in nested Gelt worktrees
created: 2026-12-15
status: implementation-candidate
---

# FLEET-464 Go build provenance in nested Gelt worktrees

Go 1.26.12 can build the intended sources from a clean nested linked
worktree while embedding the enclosing checkout's revision and dirty bit.
Even `-buildvcs=true` allowed this mismatch. Use the reviewed full commit
from the review record as the independent comparison value.

## Check the built file

`scripts/gelt-verify-build REVIEWED_FULL_SHA BINARY` reads a regular file
on Linux with Python 3 and the local Go toolchain. It passes the open
descriptor to `go version -m -json` through `/proc/self/fd`. Each of
`vcs=git`, `vcs.revision=<reviewed SHA>` and `vcs.modified=false` must occur
exactly once. The verifier hashes the same open file and rechecks the path's
device, inode, size and nanosecond modification and change times.

Success exits 0 and prints the three settings and SHA-256 on one line.
A missing, dirty, ambiguous or mismatched stamp, failed inspection or
detected file change exits 1 without a receipt. Incorrect argument count
or a revision other than 40 lowercase hex digits exits 2. Keep exclusive
custody of the artifact and recheck its checksum before use. Embedded
metadata cannot prove source integrity against a malicious builder.

## Build from a nested checkout

Follow the isolated Linux environment in the
[FLEET-474 verification procedure](FLEET-474.md#verification-procedure).
Start at the intended clean checkout root with no inherited Git overrides.
Supply `REVIEWED_SHA` from the review record and an absolute private
`ARTIFACT_DIR` outside the checkout. The Git overrides apply only to
each build. A linked checkout's `.git` can be a file.

```sh
(
    set -eu
    : "${REVIEWED_SHA:?}" "${ARTIFACT_DIR:?}"
    root=$(git rev-parse --show-toplevel)
    git_dir=$(git rev-parse --absolute-git-dir)
    test "$root" = "$(pwd -P)"
    test "$(git rev-parse HEAD)" = "$REVIEWED_SHA"
    changes=$(git status --porcelain)
    test -z "$changes"
    out=$(mktemp -d "$ARTIFACT_DIR/gelt-stage1.XXXXXXXX")
    build_variant() {
        binary="$out/$1"
        shift
        GIT_DIR="$git_dir" GIT_WORK_TREE="$root" \
            go build -p 1 -buildvcs=true "$@" -o "$binary" ./cmd/gelt-ai-stage1
        go version -m "$binary"
        scripts/gelt-verify-build "$REVIEWED_SHA" "$binary"
    }
    build_variant ordinary
    build_variant prepare -tags=gelt_stage1_offline_prepare
)
```

Check the command path, compiler, platform and expected tags separately
in the displayed output. Preserve the checksum for each variant. Never
accept a binary with a failed check or disable stamping to hide a mismatch.
The verifier does not execute either file, authorize provisioning or
dispatch, or change any [activation prerequisite](Offline-OpenAI-Advisory-Budget-Boundary.md#activation-prerequisites).

## Observed evidence

Before editing, both builds used clean merged master
`d8b1af7043c4a0f0cd13472d0de5e923915f6497` on Linux amd64 with Go 1.26.12.
Without the overrides both reported the enclosing revision
`dad820fc85dce4c0df544ec989dcceafd48be233` and `vcs.modified=true`.
Both scoped builds reported the reviewed master revision and
`vcs.modified=false`. The verifier then checked all four saved binaries
against that master SHA. Independent `sha256sum` checks matched before and
after inspection. These hashes identify only those local builds.

| Build | Git overrides | Exit | SHA-256 |
| --- | --- | --- | --- |
| Ordinary | None | 1 | `83d4c1f12e565c31a196072b1d3dc392a28653d8951164337332c5a73fac8cbb` |
| Prepare | None | 1 | `382b273090e277e7aee069099776a1a60e062b1f48f3698960539fbb7ca054a0` |
| Ordinary | Scoped | 0 | `fc1e6e6daa1f954ef0e36bdd78f3a70a3187cbae7375f29cd10945cb7694fde5` |
| Prepare | Scoped | 0 | `99a1403b8c443c5c61aa271fd75bd6116b0e20ea36e5cc268333460408f63118` |

Run `python3 -B scripts/test_gelt_verify_build.py -v` for the isolated
regression. It builds disposable clean, dirty and unstamped binaries,
checks a clean file without execute permission, and covers a wrong SHA,
a shortened SHA, unusable inputs and replacement during inspection.

## Local review and completion

| Changed path | Purpose |
| --- | --- |
| `scripts/gelt-verify-build` | Inspect the embedded Git stamp and hash the open file |
| `scripts/test_gelt_verify_build.py` | Exercise the verifier as a process with disposable binaries |
| `docs/specs/FLEET-464.md` | Record the procedure, limits and build evidence |
| `docs/specs/FLEET-474.md` | Link the procedure from Stage 1 verification |

All three process tests passed on staged tree
`404a32a21e557ae39a1b64b8898b27e6e31fabb2`. The seven rejection cases
and the separate replacement test issued no receipt. All 39 packages
passed `go test -race -p 2 -count=1 ./...`. Vet, patch lint, shell syntax,
YAML and whitespace checks passed. Independent functional and adversarial
reviews of the four-file diff found no blocker or high-severity issue.
The functional reviewer requested this inventory and test record.
Final commit review, clean builds, designated Astra review and hosted CI
are recorded separately.
