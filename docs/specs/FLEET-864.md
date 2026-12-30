---
ticket: FLEET-864
issue: 733
pr: 742
scope: Patch the Paper2Agent dependency lock and verify offline numerical parity
tier3_locked: true
activation: false
allowed_paths:
  - research/paper2agent/**
  - docs/specs/FLEET-864.md
---

# Paper2Agent dependency upgrade

The Dependabot snapshot for [#733](https://github.com/Zkrausman/Gelt/issues/733)
contained 20 open alerts, two on the manifest and 18 on the lockfile.
The eight upgrades below cover every reported floor. No packages were added
or removed. GitHub reassesses alert status on the default branch.

| Package | Previous | Patched minimum | Verified lock |
| --- | --- | --- | --- |
| fastmcp | 4.0.3 | 4.1.2 | 4.1.2 |
| fastmcp-slim | 4.0.3 | 4.1.2 | 4.1.2 |
| authlib | 1.8.0 | 1.9.1 | 1.9.1 |
| dnspython | 2.8.0 | 2.9.2 | 2.9.2 |
| joserfc | 1.7.5 | 1.7.6 | 1.7.6 |
| opentelemetry-api | 1.45.1 | 1.45.2 | 1.45.2 |
| pytest | 8.4.2 | 9.0.3 | 9.0.3 |
| setuptools | 84.0.0 | 84.1.0 | 84.1.0 |

## Changed files

- `research/paper2agent/pyproject.toml` pins FastMCP and pytest and enforces
  the six transitive minimums through uv constraints.
- `research/paper2agent/uv.lock` records the resolved versions and hashes.
- `research/paper2agent/delivery.py` updates only the lock digest in `PINS`.
- `research/paper2agent/NOTICE.md` records the upgraded FastMCP licenses.
- `research/paper2agent/README.md` distinguishes the current runtime from
  the archived reference run.
- `docs/specs/FLEET-864.md` records the
  [approved scope](https://github.com/Zkrausman/Gelt/issues/733#issuecomment-8210572467)
  and verification results.

## Verification of the dependency change

Luna returned PASS for `3c4de749c3b9a06e2087fe45e3fe8623639dc455`.
[CI run 52675278022](https://github.com/Zkrausman/Gelt/actions/runs/52675278022)
passed all three jobs on that commit. The documentation correction requires
its own exact-head CI and review checks before merge.

With CPython 3.12.14 and uv 0.12.19, the lock check, frozen wheel-only sync
and compatibility check passed. All 16 changed archive URLs, sizes and hashes
matched PyPI. The new lock SHA-256 is
`35d34b2078594b8dc47fffa9e8e5819d74f6d172ab69f9a99a52e3ca9dcdc73b`.
The PyPortfolioOpt, FastMCP and CLARABEL license texts matched the wheels.
FastMCP Slim declares Apache-2.0 without a separate license file. The fourth
retained text, the Paper2Agent MIT license, stayed unchanged.

### Offline results

- `test_adapter.py`, `test_delivery.py` and `test_edge_cases.py` passed
  103 tests and 3 subtests. Local stdio discovery negotiated MCP 2026-07-28
  and exposed only `min_variance`.
- The browser import test pins the historical FastMCP 4.0.3 evidence.
  All three checked-in artifacts stayed unchanged. Fresh `verify.py` runs
  in temporary directories passed all 18 comparisons each. Against the
  historical fixture, weights and raw variance matched exactly. Normalized
  variance differed by one floating-point step. Solver settings, numerical
  dependencies and tolerances stayed unchanged.
- The extracted 19-file source package passed an offline frozen sync,
  97 packaged tests and all 27 finite JSON parity cases, including 18
  expected rejections. The checkout and extracted runs produced identical
  `mcp-output.json` bytes with SHA-256
  `1964b4310f31cd4777e44c4248927385e283ecf4618e063f4e362b715e94d621`.
- The diff guard found zero new wiring islands. All 32 guard tests and the
  datalake (61), intake (37) and stats (24) suites passed. Go 1.26.12 tests
  passed across 60 packages both with and without `-race`. Vet, build,
  golangci-lint v2.15.0 and govulncheck v1.10.0 passed.

The numerical checks used a fixed non-market covariance fixture. Verification
involved no broker requests, orders, credentials, holdout access, paid spend
or change in trading authority.
