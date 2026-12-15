---
type: Specification
title: FLEET-475 offline Stage 1 persistent ledger candidate
created: 2026-12-15
status: implementation-candidate
dispatch_enabled: false
---

# FLEET-475 offline Stage 1 persistent ledger candidate

This Linux candidate starts from merged
`16125ebc7fc262cd234252293ddf9fc178e1d5d6`. It has no approved target,
UID or ledger identity. The [activation prerequisites](Offline-OpenAI-Advisory-Budget-Boundary.md#activation-prerequisites)
remain in force. No command accepts a path, UID, approval or reset input.

## Build and authority

| Build tags | `--prepare-ledger` | `--provider-smoke` |
| --- | --- | --- |
| None | Disabled, exit 2 | Disabled, exit 2 |
| `gelt_stage1_offline_prepare` only | [Disposable preparation](FLEET-474.md) only | Disabled, exit 2 |
| `gelt_stage1_persistent_prepare` alone or with the disposable tag | Disabled, exit 2 | Disabled, exit 2 |

The persistent candidate excludes the disposable target and blocks the
provider route before credential lookup. Its source supplies an empty path,
UID -1 and no filesystem identity. Incomplete pins or any dispatch approval
disable preparation before filesystem access. Only package tests supply
complete pins for temporary directories. No test identity can authorize
a future release.

## Bootstrap contract

1. Require the selected effective UID, an existing absolute canonical parent
   with exact mode 0700, and a match between its path and open handle. Check
   ownership, device, inode and filesystem type before and after preparation.
   Refuse read-only filesystems, tmpfs and ramfs. Require an empty parent
   before creation. Afterwards allow only `stage1/usage.sqlite`.
2. Use the shared exclusive bootstrap. Create `stage1` with mode 0700 and
   `usage.sqlite` with mode 0600 on the same device. Hold the original
   parent, child and database descriptors. Retain the existing checks on
   cancellation, the attempt marker, link count, permissions, identities,
   empty schema and the SQLite immediate transaction with `synchronous=FULL`.
3. After commit, check the entries and sync the open database, child directory
   and parent directory in that order. Check the entries again. Read the
   committed nonce, pristine state and SQLite quick check through a fresh
   connection. A failed sync, failed close of a held descriptor, observed
   cancellation or inconsistent state withholds the identity. Preserve any
   remaining state. Repeated preparation cannot adopt, delete or repair it.
4. Preserve the [existing digest format](FLEET-474.md#preparation-and-identity)
   binding the canonical path, child and database device and inode pairs,
   and fresh nonce. The persistent helper rechecks its parent and directory
   contents before releasing that digest. No raw nonce appears in a receipt.

The disposable build uses the same sync sequence. Its tmpfs state remains
temporary. The Linux `fsync(2)` manual distinguishes syncing a file from
syncing its containing directory. On the clean base, a trace of the
disposable command showed SQLite syncing its journal, child directory and
database. It issued a receipt without syncing the parent containing
`stage1`. The candidate trace on disposable disk storage showed three
additional successful syncs in database, child, parent order.

## Verification procedure

Use the isolated Linux environment in [FLEET-474](FLEET-474.md#verification-procedure)
with Go 1.26.12, private disk-backed scratch for `GOTMPDIR` and `TMPDIR`,
offline dependencies and no credentials or external network. Run the
following checks serially.

- Test `./cmd/gelt-ai-stage1 ./internal/aistage1` with
  `go test -p 1 -parallel 1 -count=1 -v`. Repeat with the persistent tag,
  including a race run. Verify the disabled command and both tag combinations
  on a fresh disposable mount. Require an actual pass of
  `TestStage1OfflinePreparation` for the disposable tag alone.
- Trace `TestStage1PersistentDurability` on disk. Check descriptor order,
  modes and a digest independently reconstructed from a read-only SQLite
  connection. Repeat just this test with both temporary variables pointing
  at private tmpfs and require the `volatile_refused` subtest. That subtest
  supplies no successful bootstrap evidence.
- Exercise failed sync and cancellation at all three steps, simultaneous
  callers, partial state, wrong pins, changed contents and repeat refusal.
  Check that failure returns zero attempts and no identity.
- Use the [FLEET-464 procedure](FLEET-464.md#build-from-a-nested-checkout)
  for each variant. Verify the exact reviewed SHA, clean stamp, platform,
  command, tags and SHA-256 separately. Keep build checksums separate from
  any ledger digest. Ordinary hosted CI covers the default build.

## Remaining release boundaries

The owner must first select one existing canonical private parent on the
Gelt host and its numeric owner UID. Verify the intended filesystem,
parent device and inode, mount stability, storage durability and exclusive
custody before pinning the target in a separately reviewed build. The
parent must already be durably established. Filesystem metadata and
successful syncs on scratch cannot establish host durability, power-loss
recovery, protection against privileged changes or rollback of a whole
filesystem.

Actual one-time provisioning requires separate authorization for that
exact artifact and destination. Independently verify its fresh identity
before considering a separate dispatch release. Never reuse a disposable
digest. Billing evidence, full exposure bounds and the owner-only
FLEET-458 operation remain separate. No installation, service, provider
call, broker access or order is part of this candidate.

## Changed files

| Paths | Change |
| --- | --- |
| `internal/aistage1/ledger_files.go` and `recovery_test.go` | Hold and sync the original entries and check that rejected state never reaches sync |
| `internal/aistage1/preparation_disabled.go` and `preparation_offline_linux.go` | Select the ordinary and disposable variants |
| `internal/aistage1/preparation_persistent_linux.go` and `preparation_persistent_linux_test.go` | Keep the target unset and exercise the private helper with disposable state |
| `cmd/gelt-ai-stage1/prepare_disabled_test.go` and `prepare_offline_linux_test.go` | Verify the applicable CLI result for each tag combination |
| `docs/specs/FLEET-475.md` and `Offline-OpenAI-Advisory-Budget-Boundary.md` | Document preparation, evidence limits and the unchanged activation requirements |

## Staged completion report

On tree `ad0b2fe106a36953bc2d74a54245def2cb40e7fd`, all 15 local
checks passed. The focused suites passed 27 named tests and subtests each
for the ordinary and disposable builds, 48 each for the persistent build
with and without the race detector, and 15 for the mixed build. The tmpfs
refusal ran separately. Twenty repetitions with two concurrent callers
in one process each produced one receipt. The disk trace confirmed the
three syncs. Each injected sync failure and cancellation withheld the
identity and repeat preparation preserved the existing entries.

All 39 packages passed `go test -race -p 2 -count=1 ./...`. Vet and
patch lint passed for ordinary, persistent and disposable builds.
Functional and adversarial reviewers found no blocker or high-severity
issue and requested this inventory and result summary. Final commit
reviews, clean binary verification, designated Astra review and hosted CI
remain separate checks.
