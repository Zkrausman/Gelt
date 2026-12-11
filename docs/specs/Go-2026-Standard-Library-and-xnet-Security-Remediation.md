---
type: Specification
title: Go standard-library and x/net security remediation
status: in-review
date: 2026-12-10
---

# Objective

Resolve the standard-library and `golang.org/x/net` findings reported by the
failed `govulncheck` job in PR #246 using the smallest supported versions
identified by the official Go vulnerability database and module metadata.

# Implemented scope

- CI uses Go 1.26.12, which includes the standard-library security fixes for
  GO-2026-7049, GO-2026-7051, and GO-2026-7052 on the existing Go 1.26 patch
  line.
- The module minimum is Go 1.26.0, matching the minimum declared by
  `golang.org/x/net` v0.64.0.
- `golang.org/x/net` is upgraded from v0.17.0 to the first fixed release,
  v0.64.0. Its required module graph selects x/crypto v0.60.0, x/sys v0.50.0,
  x/term v0.48.0, and x/text v0.44.0.
- No production source, broker, order, credentials, or operational code changes
  are included.

# Source references

- [GO-2026-7049](https://go.googlesource.com/vulndb/+/refs/heads/master/data/reports/GO-2026-7049.yaml)
- [GO-2026-7051](https://go.googlesource.com/vulndb/+/refs/heads/master/data/reports/GO-2026-7051.yaml)
- [GO-2026-7052](https://go.googlesource.com/vulndb/+/refs/heads/master/data/reports/GO-2026-7052.yaml)
- [Go 1.26 release history](https://go.dev/doc/devel/release#go1.26.12)
- [x/net v0.64.0 go.mod](https://github.com/golang/net/blob/v0.64.0/go.mod)
- [Go module `go` directive](https://go.dev/ref/mod#go-directive)

## Changed files

- `.github/workflows/ci.yml`: use the fixed Go 1.26.12 CI patch.
- `go.mod` and `go.sum`: set the Go 1.26.0 module minimum and select x/net
  v0.64.0 with its required compatible module graph.
- `AGENTS.md`, `docs/ONBOARDING.md`, `docs/wiki/Quickstart.md`, and
  `docs/wiki/Testing.md`: align active setup guidance with the module minimum
  and CI patch.
- `docs/specs/AI_Development_Readiness.md`: correct its current Go requirement
  summary.
- `docs/specs/Go-Static-Analysis-and-Vulnerability-Checks.md` and
  `docs/specs/Go-Stdlib-Numerical-Fuzz-Properties.md`: preserve historical
  verification versions while linking to the current remediation.
- This specification records the scope and verification.

# Verification

- `go mod tidy` completed; `go mod tidy -diff` reports no changes.
- `go mod graph` confirms the x/net v0.64.0 requirements listed above.
- `go test -p 1 ./pkg/pricing ./pkg/notify ./pkg/shadow` passed.
- `git diff --check` passed.
- On the pre-receipt code head `e31c4222eac659e8d69f6ce3088f5078634aa5e8`
  against base `d28c69bd022a894efc065c24af9bbca1393cb7dd`, fresh independent
  functional and adversarial reviews reported no blocker or high findings; the
  review receipts are summarized in PR #247.
- Hosted Gelt CI run [48702295703](https://github.com/Zkrausman/Gelt/actions/runs/48702295703)
  passed on that exact pre-receipt head. Its lint, govulncheck, build, tests,
  bounded numerical fuzz, and vet steps all completed successfully.
- Hosted Gelt CI run [48705340979](https://github.com/Zkrausman/Gelt/actions/runs/48705340979)
  also passed on exact receipt commit `a1f538ee7fb7d846415fd8be732c30fc419ed0a4`.
  Each step completed successfully; later receipt changes require their own
  exact-head review and hosted CI.
- Hosted Gelt CI run [48706075178](https://github.com/Zkrausman/Gelt/actions/runs/48706075178)
  passed on exact head `0228728d6e941dedec41020e805fcf4c5da980c6` against base
  `d28c69bd022a894efc065c24af9bbca1393cb7dd`. Lint, govulncheck, build, race
  tests, bounded numerical fuzz, and vet all completed successfully.
- Final review and hosted CI receipts for the final PR head are tracked on PR
  #247; earlier run IDs above identify their exact historical heads.
- The full local race, fuzz, vulnerability, vet, and build suites remain
  assigned to the exclusive local verification slot.
