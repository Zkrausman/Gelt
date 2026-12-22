---
ticket: FLEET-583
base: 6b895593e499902df7fe16ca005f3ad9ffc82245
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

Only `ops/verify_all.sh` and this record change. The runner now requires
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

The first full run took 59.38 seconds and returned 1 with 23 PASS,
7 SKIP and 1 FAIL. All three required suites passed. FLEET-581 added
TestRiskPositionWire, which starts a loopback listener before its assertions.
The seccomp filter denied that socket in pkg/server.
