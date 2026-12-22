---
ticket: FLEET-583
base: fc20f272a571c32db4d9fe53b7da325e711d0cc9
scope: offline verification runner and evidence
activation: false
---

# Offline verification integration

Run from a trusted Linux checkout with local Git history and origin/master,
cached modules and Go 1.26.12 on PATH. Run outside any enclosing heavy-test
lock. The runner owns the shared lock once. Its clean environment uses
temporary HOME, DB_PATH and fixture storage, disk GOTMPDIR, two Go workers
and the existing seccomp filter for every check and its descendants.

```sh
bash -n ops/verify_all.sh && bash ops/verify_all.sh --dry-run
bash ops/verify_all.sh
```

The runner in `ops/verify_all.sh` now requires
recursive architecture tests on the checkout. The security fixture suite
also runs archcheck on a committed snapshot, verifies negative policy
fixtures and checks dry-run output protection. It deliberately unsets the
optional vulnerability database, so govulncheck is listed separately as
SKIP. The fleet suite exercises temporary backup, restore, integrity and
health fixtures. None of these checks establishes service readiness.

## Results

Syntax and dry run passed. Unknown options returned 2. Lock contention
returns 1 before checks. A failing required check returns 1 after the
remaining checks finish. The summary counts top-level rows only.

The first full run on base 6b89559 took 59.38 seconds and returned 1 with 23 PASS,
7 SKIP and 1 FAIL. All three required suites passed. FLEET-581 added
TestRiskPositionWire, which starts a loopback listener before its assertions.
The seccomp filter denied that socket in pkg/server.

The owner authorized one additional test-only file, `pkg/server/shadow_test.go`.
TestRiskPositionWire now uses a serial, in-process HTTP transport limited
to the synthetic telemetry POST. It restores the previous transport with
test cleanup. Temporary HOME and USERPROFILE, the response data and every
wire assertion remain intact. No loopback listener or new test exclusion
is needed. The focused race check passed three repetitions after rebase.

```sh
go test -race -p 2 -count=3 -run '^TestRiskPositionWire$' ./pkg/server
```

With Go 1.26.12 and warm build caches, the corrected full command
finished in 53.71 seconds wall time (53 seconds in the runner) and
returned 0 with **24 PASS, 7 SKIP, 0 FAIL**. The dry run returned 0
with 31 SKIP and no executed checks. The architecture, security and fleet
rows passed in 1, 2 and 2 seconds respectively. The seven exclusions
cover notification loopback tests, risk_test.go, TestCobaltOpsStream,
govulncheck, Playwright, the intake loopback test and scientific pytest.
The synthetic risk-position test ran within the passing server suite.
