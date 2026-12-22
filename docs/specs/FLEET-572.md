---
ticket: FLEET-572
scope: offline verification
status: no-go
activation: disabled
---

# Stage 2 readiness decision

**NO-GO for activation.** The offline checks exercise repository behavior.
They cannot establish operator identity, account state, spending authority
or service readiness. No Stage 1 rerun or change to trading authority is included.

| Owner gate | Evidence still needed |
| --- | --- |
| [FLEET-489](FLEET-489.md) paid LLM | Separate spend approval, organization scope and reconciliation of costs and outstanding commitments. A delayed cost report alone cannot prove the $90 cutoff or $100 cap. |
| FLEET-509 authentication | Owner confirmation of deployment wiring, trusted access, credential handling and audit behavior. The [offline guard](FLEET-534.md) does not prove deployed enforcement. |
| FLEET-478 Tier 3 | Locked. Only an explicit owner upgrade to the repository trading authority can change this. |

## Run from the repository root

The only changes are this dossier and executable `ops/verify_all.sh`.
Use a trusted clean Linux checkout with local `origin/master`, Git, Bash,
flock, libseccomp.so.2, Python 3.12+ and Go 1.26+ with cached modules.
Run `bash -n ops/verify_all.sh` then `ops/verify_all.sh --dry-run` to
inspect the plan. Dry runs mark checks SKIP and prove no check passed.
Run `ops/verify_all.sh` directly without an enclosing lock. Contention on
`/tmp/zack-gelt-heavy-tests.lock` fails immediately. A required failure
returns nonzero after the other checks finish. Invalid options return 2.

The diff guard compares committed HEAD with its local merge base. Tests use
the checkout. Each check inherits a socket-blocking Linux seccomp filter,
an allowlisted environment, temporary HOME, DB_PATH and fixtures under `/tmp`.
Compiler scratch stays on disk.
Local Go build caches may warm. The runner disables module, checksum,
toolchain and Git downloads. No installs, provider calls, runtime checks,
operator configuration reads or service actions are part of the plan.
The filter is required and applies to child processes. This is a runner for
reviewed repository code, not a filesystem sandbox for arbitrary source.

## Coverage and exclusions

- Go runs uncached focused tests for shadow E2E, money, notify, risk,
  portfolio, accounting, metrics and server. Architecture tests run when
  `test/archcheck` exists. The script uses two Go workers.
- Even local HTTP listeners are excluded. Four notification tests,
  TestCobaltOpsStream and intake's test_loopback require sockets.
  The risk package runs by file because `risk_test.go` starts an HTTP
  server in init even when individual tests are filtered. That whole file
  is excluded. The opt-in Cobalt pixel test also needs loopback HTTP.
  Chromium startup requires sockets, so Playwright is explicitly skipped
  regardless of installation. Under the same socket filter, Python's stdlib
  HTMLParser checks that each of the eight required dashboard IDs occurs
  exactly once in each of the four theme files. This checks static markup
  only. Browser rendering and interaction remain untested.
- Python unittest covers datalake, intake, stats, corpus, evals, monitor,
  stress, rotation, sandbox and campaigns. Paper2Agent has pytest-only
  modules with scientific dependencies. An inline stdlib unittest checks
  its existing delivery file manifest, immutable pins and artifact JSON.
  Scientific parity, MCP execution and interactive behavior remain unverified.

## Local evidence

On base `1fbcf842`, Bash syntax passed and the dry run took 0.051 s
wall time. An unknown flag returned 2 and a busy lock returned 1.
An initial run with fixture journals on disk exceeded the shadow test's
five-second deadline. The runner reported the failure, continued and
returned 1. The final script restores system temp for those journals
while retaining disk GOTMPDIR. See the PR for the frozen-source run.
