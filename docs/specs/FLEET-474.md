---
type: Specification
title: FLEET-474 offline Stage 1 ledger preparation
created: 2026-12-15
status: implementation-candidate
dispatch_enabled: false
---

# FLEET-474 offline Stage 1 ledger preparation

This Linux build verifies the [Stage 1 activation prerequisites](Offline-OpenAI-Advisory-Budget-Boundary.md#activation-prerequisites)
for creating and identifying a disposable ledger. It supplies no production
target or paid authority. The reviewed base is
`0ecc33c4d50811ec768640bef4ac69f585cbbe8f`.

## Command contract

The existing `gelt-ai-stage1` command uses the same argument parser in both
builds. Only the Linux build with the compile-time tag
`gelt_stage1_offline_prepare` contains the preparation target. That build
rejects any nonempty dispatch approval and returns from the provider route
before ledger access, credential lookup or transport construction. The
ordinary build has no preparation target and retains empty dispatch authority.

| Invocation | Ordinary build | Offline preparation build |
| --- | --- | --- |
| No arguments | Disabled, exit 0 | Disabled, exit 0 |
| `--provider-smoke` | Disabled, exit 2 | Disabled, exit 2 |
| `--prepare-ledger` | Disabled, exit 2 | Prepared once, exit 0. Refusal exits 1 without an identity. |
| Repeated, combined or unknown arguments | Usage, exit 2 | Usage, exit 2 |

Every JSON result reports zero transport attempts and an unverified provider
hard cap. Only success includes `ledger_id`. There is no path, identity,
approval or reset input. A write error returned by the JSON encoder exits
1. A closed stdout pipe can instead terminate the process with SIGPIPE.
Once the child exists, a further invocation cannot reissue the receipt.

## Preparation and identity

Run only in a fresh private mount and network namespace without credentials.
The caller provides an empty, owner-only Linux tmpfs at the fixed absolute
path `/run/gelt-fleet-474-offline`. The command requires mode 0700, root
inode 1 and a device distinct from `/run`. It never creates the mount.
Missing, linked, public, nonempty or ordinary directories fail closed.

1. Check cancellation and the attempt marker. Create `stage1` exclusively
   with mode 0700 and `stage1/usage.sqlite` exclusively with mode 0600.
   A competing process cannot claim an existing child. Check ownership,
   exact modes including special bits, device and inode pairs, link count,
   zero length and absence of an attempt marker before SQLite opens the
   file. Repeat the checks under its immediate write lock and require an
   empty schema before writing.
2. Commit the schema and a random nonce in the existing SQLite transaction.
   Discard the writer connection and read the file through a fresh connection
   in the same one-connection pool. Require SQLite quick check, the original
   nonce, null scope, generation zero, both pause bits clear and no
   reservations or receipts.
3. Recheck file and directory identity, privacy, the marker, mount contents
   and cancellation. Return the lowercase SHA-256 of
   `absolute-path|child-device:child-inode|file-device:file-inode|nonce`
   with decimal device and inode numbers. No raw nonce appears in output.

Cancellation observed before creation leaves no state. Interruption during
creation can leave a child or database. Preserve it, withhold the identity
and refuse another preparation. There is no automatic cleanup, repair or
replacement. Exclusive custody of the mount remains necessary. The digest
cannot prevent privileged tampering, rollback of the entire filesystem or
loss of tmpfs on teardown. Discard the entire isolated test namespace.
Never copy its identity into another build or approval.

## Verification procedure

Use a clean checkout with Go 1.26.12 on Linux amd64, an empty environment
with only tool and cache paths restored, local dependencies and no external
network. Serialize checks. Run `go test -p 1 -parallel 1 -count=1` on
`./cmd/gelt-ai-stage1 ./internal/aistage1` with and without the tag.
For each tagged preparation test give the private namespace a fresh
`/run` and target using these Bubblewrap mount options.

```text
--unshare-net --perms 0700 --tmpfs /run --perms 0700 --tmpfs /run/gelt-fleet-474-offline
```

Require an actual pass of `TestStage1OfflinePreparation`. A skip on a
machine without the mount supplies no preparation evidence. Build both
variants of `./cmd/gelt-ai-stage1` with `go build -p 1 -buildvcs=true`
and separate output files. Use the [prebuilt reader](FLEET-486.md) for the reviewed commit,
`vcs.modified=false`, platform and expected tag. Record each artifact's
SHA-256 separately. The ordinary CI run covers the default build.
For a nested linked checkout, see the [scoped Git settings and build
verifier](FLEET-464.md#build-from-a-nested-checkout).

Within one disposable mount compare first and repeated invocation, verify
the digest independently against read-only SQLite state and filesystem
metadata, and exercise both disabled provider routes. Use separate fresh
mounts for cancellation, failure, contention and damaged state. Retain only
sanitized verification results.

## Local verification results

Tests on staged implementation tree
`21c3fcc687c7434cdd6ac2fa6c74f78ee7f7b516` passed all 190 focused tests
and subtests per run in the ordinary build, tagged build and tagged race
run. All 39 packages passed `go test -race -p 2 -count=1 ./...`. Vet and
patch lint passed for both variants. Both binaries carried the expected
precommit `vcs.modified=true` stamp. Final clean artifact verification
must use the exact reviewed commit.

The 25 isolated scenarios covered 106 CLI invocations. Successful
preparation matched an independent digest calculation. A competing
process, early and late cancellation, failed sync, substituted files,
changed permissions and attempted reentry produced no new identity.
Both provider routes stayed disabled. The traces showed no network calls.
Output to `/dev/full` returned exit 1. A separate closed-pipe check
observed SIGPIPE. In both cases another preparation was refused and
the database inode and contents were unchanged.

## Local review and completion

The first adversarial review identified a substitution window before
SQLite opened the file and a check that allowed special permission bits.
The offline tests reproduced both findings. Fresh functional and
adversarial reviews verified the corrected checks and the preserved
contents of the substituted database. A further review distinguished a
closed pipe from an encoder error and requested recorded test results.
Both reviewers cleared the corrected ten-file diff at
`f1f22a4910f2f18a0fc9f142be9c0e67cdf7d7b0` before this closeout.
Final commit review, clean binary checks, hosted CI and designated Astra
review are separate gates. These results authorize no production action.

## Separate future releases

Persistent provisioning requires its own owner-approved absolute target,
source review, clean artifact, successful exclusive creation and independent
identity verification. A later dispatch release must pin that persistent
digest and independently satisfy all of these gates.

- Obtain explicit owner scope before authenticated preflight. Bind the
  isolated project, exclusive credential, exact serialized request, model,
  service tier, price version and approved UTC window. Exclude all competing
  writers for the entire authorization.
- Prove the complete billable input bound, including schema, metadata and
  provider framing. Cover output and reasoning limits, rates, multipliers
  and surcharges. Neither wire length nor the provisional card proves billing.
- Account for existing gross exposure, pending or uncertain liabilities
  and outside spend. Prove the persistent $2 campaign, $90 UTC-month local
  stop and $100 total cap together, including provider enforcement lag.
  A configured limit or alert alone is insufficient.
- Require separate exact-source review, CI and owner authorization for the
  pinned artifact, ledger, window and maximum exposure. No paid smoke,
  credential check, deployment or service activation occurs here.

## Changed files

- `internal/aistage1/preparation_disabled.go` and
  `internal/aistage1/preparation_offline_linux.go` separate release authority.
- `internal/aistage1/provider_runner.go` denies dispatch for the offline build.
- `internal/aistage1/ledger_files.go` checks cancellation, committed state
  and the exclusively created filesystem entries.
- `internal/aistage1/recovery_test.go` covers interruption and nonce substitution.
- `cmd/gelt-ai-stage1/main_test.go`, `prepare_disabled_test.go` and
  `prepare_offline_linux_test.go` cover the common CLI and both variants.
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md` and this
  specification describe the authority split and evidence.
