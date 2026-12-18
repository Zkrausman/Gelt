---
type: Specification
title: FLEET-484 Legacy paper runner safety flags
status: offline-candidate
execution_enabled: false
---

# Legacy paper control validation

On the #297 baseline, decoding JSON null into a Go boolean left the field
at its zero value. The legacy runner could treat unknown safety state as
clear. The three required schema-v1 flags are `breaker_tripped`,
`lockout_latched` and `reconciliation_pending`.

## Contract

In `pkg/shadow/paper_runner_control.go`, each exact decoded field name
must occur once and its value must be the JSON token true or false.
The existing unique-key check also rejects escaped duplicate names. Reject
additional case-folded aliases of these flags before the case-insensitive
Go struct decoder can overwrite a value. Keep historical field ordering,
whitespace, optional operator latch semantics and all dependency checks.

Failure returns zero state and the existing fixed control error. The paper
run and control command paths retain their fixed diagnostics. No payload
logging, fallback, automatic repair, writer format, migration, configuration
or broker change is introduced. Existing save validation also refuses to
overwrite invalid history. Crypto replay retains its exact writer-byte
comparison and existing fixtures.

## Offline verification

- `pkg/shadow/paper_runner_flags_test.go` froze sanitized historical examples
  against the original reader in commit `8db3bc77`. Clear controls include
  omitted and explicitly empty dependent strings and an uninitialized
  baseline. True examples retain breaker, lockout and pending dependencies.
- `pkg/shadow/paper_runner_rejection_test.go` covers each missing, null,
  nonboolean, duplicate, aliased or malformed flag, both false/null orders,
  all three null together, inconsistent dependencies and mutation refusal.
- `cmd/gelt/shadow_runner_legacy_flags_test.go` uses the existing injected
  paper runner fixture for ordinary runs and kill-switch requests. Before
  the fix all six null cases reached the fake client. Afterward they return
  failure with no receipt or client calls. The control bytes, inode and
  modification time stay unchanged. No downstream journal appears. The
  test pre-creates the normal synchronization file.

From the repository root with cached dependencies, run

```sh
GOPROXY=off go test -race -count=1 -run 'Test(LegacyFlag|ShadowRunnerLegacyFlag|PaperRunnerControl|CryptoRunnerUnknownControl)' ./pkg/shadow ./cmd/gelt ./pkg/ai
```

Focused tests passed with synthetic inputs. Exact-source receipts accompany
the candidate. No provider, account, installed state or operational
readiness is tested.
