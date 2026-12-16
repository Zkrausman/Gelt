---
type: Specification
title: FLEET-477 Stage 1 offline target and request verification
created: 2026-12-15
status: implementation-candidate
dispatch_enabled: false
---

# FLEET-477 Stage 1 offline target and request verification

Base `b0cc1ef6070a6a6f8edfff092ed104760e28f2a2`. This Linux change
consolidates the [persistent preparation checks](FLEET-475.md) and the
[Stage 1 request boundary](Offline-OpenAI-Advisory-Budget-Boundary.md#activation-prerequisites).
The owner selected a local directory for the one-shot campaign. Its
custody is separate from the [future runner](../../deploy/paper-runner-operations.md).
No real directory, ledger, credential or dispatch approval accompanies this source.

## What the binary can check

Run `gelt-ai-stage1 --check-offline` without other arguments. It verifies
the request used by admission and emits one JSON object. A successful
check returns 0 with `status=offline_estimate`, `transport_attempts=0`,
`billing_verified=false` and `provider_hard_cap_verified=false`. It neither
reads the installation identifier nor opens a ledger. No reservation is made.
An invalid request or cost calculation withholds the estimate and exits 1.
Additional arguments produce the fixed usage message and exit 2.

| Check | Expected value |
| --- | --- |
| SHA-256 of the exact canonical parent path, no trailing slash or newline | `1353df032f3d3c010b208133ffb2584a75677f5aad5b3c37b4951d7e9c838630` |
| Effective UID and required local filesystem | 1000 and ext4 |
| Entire 485-byte request, SHA-256 | `11a773891d1e117edce0554dbd7242abf3029797256c70fa9b420e710da89fa5` |
| Model, reasoning, tier | `gpt-6.2-sol`, low, default |
| Provisional card | `2026-12-14/sol-short/v1`, no cache discount |
| Conditional maximum | 50,000 × 33 + 4,096 × 66 = 1,920,336 micro-USD |
| Required campaign hold | 2,000,000 micro-USD |

The check pins all wire bytes, including schema and campaign metadata,
and validates the parsed model, effort, tier, output limit, storage and
tool settings. The provisional gross unit prices round up the existing
$5 and $10 per million assumptions after the 6× multiplier and 10% uplift.
The 79,664 micro-USD difference cannot fund another attempt. An observation
one token beyond either approved bound pauses admission even if the charge
estimate remains below the hold. Wire length and the 1,024-byte serialization
limit cannot establish a billable token bound.

## Provisioning release contract

The path digest lets the operator compare the selected absolute path
privately. There is no path input or lookup through HOME. The persistent
build has no installation digest, literal release path, parent device or
inode. It refuses preparation before host lookup. Both preparation tags
together compile a separate refusal. The ordinary build still refuses
preparation. Only the [disposable-only build](FLEET-474.md) can prepare
its fixed private test mount. All four refuse `--provider-smoke` with exit 2.

1. Separately authorize establishing the selected empty canonical 0700
   parent and making its own directory entry durable. Independently confirm
   ownership, local storage, stable mount, durability and exclusive custody.
   No ancestor or scratch device/inode can substitute for the actual parent.
2. A future reviewed preparation build must supply the matching literal
   absolute path, device, inode and installation digest. The latter is
   HMAC-SHA-256 over `gelt/stage1/installation/v1`, keyed by the 16 decoded
   bytes of a valid Linux machine ID. Keep both identifiers private.
   The build checks UID, path hash and installation before opening the
   directory. It compares the canonical name and descriptor, mode, device,
   inode and writable filesystem. Since ext2, ext3 and ext4 share a magic
   number, the open descriptor's mount ID must also resolve to ext4 in
   the process mount table. Missing identity evidence fails closed.
3. Obtain explicit one-time provisioning approval for the exact verified
   artifact and destination. Preserve the exclusive bootstrap, database,
   child and parent sync order, committed-state readback and refusal to
   repair partial state. Verify the actual [ledger digest](FLEET-474.md#preparation-and-identity)
   independently before a separate dispatch release. Never export a raw
   nonce or adopt a disposable receipt.

An installation digest cannot prove hardware identity. Host cloning,
privileged change, whole-filesystem rollback and power-loss durability
remain external assurance requirements.

## Dispatch remains disabled

The approval is empty. A subsequent release requires the selected host and
parent, the independently verified real ledger digest, an isolated project
and key digest, exact request, approved UTC window and explicit owner
approval. Three evidence digests must identify independently reviewed records
covering the complete billable input, rates and aggregate ceiling. The
reviewed scope digest must match the resulting `stage1/v2` commitment
in `approval.scope`. It includes the request, price version and rates,
token bounds, spend limits, prior and outside liabilities, evidence,
installation and parent identity. The same commitment fences recovery.
A hash detects mismatched inputs. It cannot authenticate the evidence.
No existing campaign is migrated or rearmed.

Before any authenticated preflight obtain explicit owner scope. Verify
provider framing, schema, metadata, reasoning within the output limit,
tier, multipliers and surcharges. Establish settled, pending and uncertain
gross exposure, exclusion of other writers and a backstop covering provider
enforcement lag. Admission must fit the persistent $2 campaign, $90 local
UTC-month stop and $100 aggregate cap together. Keep unresolved holds and
independent pauses. FLEET-458 is owner-only and separately authorized.
No service, broker or trading change follows from these checks.

## Verification procedure

Use the [isolated Linux environment](FLEET-474.md#verification-procedure)
with offline modules, no credentials, no external network and private
disk scratch. Run serial focused tests with `go test -p 1 -parallel 1 -count=1`
on `./cmd/gelt-ai-stage1 ./internal/aistage1` under ordinary, persistent,
disposable and mixed tags. Repeat the persistent tests with `-race`. Use
fresh private mounts for disposable tests and a separate volatile refusal.
Require the real disposable case to pass without a skip.

For each variant use the [exact build procedure](FLEET-464.md#build-from-a-nested-checkout).
Independently verify the source revision, clean stamp, tags, platform,
binary SHA-256, source request hash, approved path digest and integer cost.
Trace the real command in isolation. Require zero network attempts, no
identity or state access by the offline check, and no usable dispatch route.
Ordinary hosted CI covers only the default build.

## Changed files

| Paths | Responsibility |
| --- | --- |
| `cmd/gelt-ai-stage1/main.go`, `main_test.go` | Offline receipt, exact argument combinations and unchanged disabled responses |
| `internal/aistage1/provider_request.go`, `provider_runner.go`, `store.go` | Shared request checks, conditional estimate, evidence pins, release commitment and target gate |
| `internal/aistage1/target_linux.go`, `ledger_files.go` | Installation, parent, mount and ledger-entry checks at open and admission |
| `internal/aistage1/preparation_target_linux.go`, `preparation_mixed_linux.go`, `preparation_persistent_linux.go` | Persistent-only build selection, mixed-tag refusal and shared directory validation |
| `internal/aistage1/target_linux_test.go`, `preparation_persistent_linux_test.go`, `stage1_test.go`, `recovery_test.go` | Synthetic evidence, parent changes, cold restart, mount identity and cost boundaries |
| `docs/specs/FLEET-477.md`, `Offline-OpenAI-Advisory-Budget-Boundary.md` | Selection, assumptions, remaining authority and verification |

## Staged verification report

On Linux amd64 with Go 1.26.12 the focused suites passed without skips.
The ordinary and disposable variants passed 227 named tests and subtests
each. The persistent, mixed and persistent race runs passed 248 each.
The final staged test changes tightened early refusal and independently
pinned a known synthetic commitment. The 46 affected checks passed.
The complete race suite passed all 39 packages on staged tree
`a8908b18e9c2ca507adedb7b3fec453ba8f49767`. Vet and patch lint passed.
An earlier run lacked the system awk link inside its isolated namespace.
Restoring read-only tool access there resolved the deployment fixture
failure without changing that fixture or any service.

Four unstamped test binaries passed 41 traced invocations with zero
network attempts. Independent calculation matched the selected path
hash, serialized request, rates and required hold. Two competing
disposable processes yielded one receipt. The repeat refusal preserved
the database. A disk trace showed successful database, child and parent
syncs in order, while persistent preparation refused volatile storage.
Ordinary simulations still run on private tmpfs. Replacing the parent
while retaining the original child, database and digest blocked consumption
without losing the reservation.

Independent functional and adversarial reviewers cleared that staged
tree without blocker or high-severity findings. Both independently
confirmed the selected path digest, request digest and conditional
maximum. The final commit, including this report, requires fresh review,
exact clean build verification, the full Linux checks, designated Astra
clearance and hosted CI. These staged results grant no provisioning or
dispatch authority.
