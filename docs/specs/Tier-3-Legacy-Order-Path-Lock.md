---
type: specification
title: Tier 3 Legacy Order Path Lock
status: in-progress
ticket: Gelt Luna PR01
timestamp: 2026-12-13T20:16:00Z
target_base: 026c1ee97085611ec06b9d3251b3ddf524cdfe42
go_version: 1.26.12
vectors:
  - T01
  - T02
  - T03
  - T04
---

# Tier 3 Legacy Order Path Lock

## Goal

Remove legacy Robinhood order reachability from the general `gelt buy` and
`gelt sell` CLI paths and the package order API. Tier 3 remains locked.

## Implemented behavior

- The `buy` and `sell` command branches print only `tier3_locked` to stderr and
  exit with status 1 before parsing operands, loading configuration, generating
  a synthetic result, or writing a journal.
- `robinhood.ExecuteMCPOrder` retains its existing signature and always returns
  `(nil, ErrTier3Locked)`. The retained private helper denies the same way and
  does not read entropy, inspect credentials, send a request, or synthesize a
  fill.
- The CLI help and Robinhood package README describe the denial behavior.
- Two fixed Linux child commands invoke actual `main` dispatch for `buy` and
  `sell` with only `SYNTHETIC 10.00`; the child cannot accept command or operand
  values from its environment. The parent reuses those two commands across four
  isolated config fixtures. A direct denial-helper regression covers
  malformed, defaulted and missing operand shapes. Isolated child homes cover
  absent/decoy configuration and app/MCP configuration-read tripwires.
- A production-source AST check rejects order-dispatch calls and the legacy
  `place_equity_order` operation literal under `cmd`, `pkg` and `internal`.
- Existing paper-only validation, unrelated offline help and the explicitly
  simulated sandbox package remain separate behaviors.

## Acceptance vectors

- **T01:** Two fixed child commands invoke actual CLI dispatch for `buy` and
  `sell` with synthetic inputs. Direct helper cases cover valid, malformed,
  defaulted and missing operands. Require exit 1, empty stdout, exact
  `tier3_locked` stderr, no config or journal side effects, no FIFO read, and no
  fake network request.
- **T02:** Direct exported/private API calls with nil and synthetic config must
  return nil plus `ErrTier3Locked`; the private seam receives a panic-on-read
  entropy source. No fake transport request is permitted.
- **T03:** Fifty concurrent alternating calls with synthetic unlock/sandbox
  environment canaries must all deny, without entropy, network access, or a
  generated order result.
- **T04:** Keep the existing unsupported-command child helper unchanged; retain
  the no-order paper dry-run and exact paper URL allowlist checks; scan shipped
  production Go source for any legacy order dispatcher call or operation.

## Review evidence

- Astra's preliminary HOLD identified environment-supplied child arguments, an
  unused test import/multi-return assertion, and the omitted `.gelt` inventory
  directory. The fixed child commands, explicit result/error assignments, and
  complete inventory address those findings.
- The independent review and Astra adversarial review each returned explicit
  CLEAN with no blocker or high-severity findings for candidate patch SHA-256
  `86ad4218f61b69957a57be62f1882c7914a3a972e79000d6358c0056bfeb284b`.
- A later exact review also returned CLEAN on updated packet SHA-256
  `240bb13c7eb5c56fa99cb5f5ab5e715f01a63082097ca0aae285844caf598bf6`.
  Both reviews predate the CI lint corrections below; the current complete diff
  requires a fresh exact-head review before merge.

## Changed files

- `cmd/gelt/main.go`
- `cmd/gelt/offline_help.go`
- `cmd/gelt/tier3_locked_linux_test.go`
- `pkg/robinhood/mcp.go`
- `pkg/robinhood/mcp_test.go`
- `pkg/robinhood/README.md`
- `docs/specs/Tier-3-Legacy-Order-Path-Lock.md`

## Verification evidence

- The checked workflow at `.github/workflows/ci.yml` pins Go `1.26.12`.
- The worktree is based on `026c1ee97085611ec06b9d3251b3ddf524cdfe42`.
- `gofmt` on the modified Go files and `git diff --check` passed.
- The focused selector passed with Go `1.26.12` and `-p 2` (exit 0):

  ```sh
  GOTOOLCHAIN=go1.26.12 go test -p 2 -count=1 -run '^(TestTier3LockedCLI|TestTier3LockedDispatch|TestTier3LockedConcurrent|TestOfflineMainHelperRejectsOtherCommands|TestShadowRunnerDefaultDryRunEvaluatesAndJournalsWithoutSubmission|TestNormalizePaperAlpacaBaseURL)$' -v ./cmd/gelt ./pkg/robinhood ./pkg/config
  ```

- The first focused attempt found one build error, an unused `telemetry` import
  left after deleting the old CLI branches. The import was removed, then the
  exact selector above passed. The same selector passed again after the CI lint
  corrections.
- Full `go test -p 2 -v -race ./...` passed on candidate commit
  `781758dea0b47f319cc7747392f7a4fab1805bbf`.
- Exact-head CI run `49163203862` on that commit failed at lint with four
  findings: unchecked denial-diagnostic output (`errcheck`), a synthetic
  `auth_token` fixture field (`G117`), and the test-owned subprocess and
  `t.TempDir` fixture path (`G204`, `G304`). Remaining CI steps were skipped.
  The fixture no longer includes an auth-token field; the two test-only
  gosec findings have narrow rationale comments, and the best-effort denial
  diagnostic has a specific `errcheck` suppression because its write result
  cannot change the unconditional nonzero exit. The exact-head CI rerun and
  fresh exact-diff reviews remain pending.
- CI run `49163870266` on follow-up commit `5daca59067dbcfbd5ad2dd476665e01d668403ef`
  cleared those findings but reported one `G702` taint warning because the
  child executable path came from `os.Args[0]`. The child now uses
  `os.Executable()` to obtain the running test binary directly; exact-head CI
  and fresh exact-diff reviews are required before merge.

## Limits

This static legacy-path lock does not qualify an unattended observer runtime,
prove process-level egress isolation, or authorize provider/broker calls, live
orders, daemon launch, deployment, or Tier 3 operation. External runtime
isolation and the later observer controls remain separate release gates.
