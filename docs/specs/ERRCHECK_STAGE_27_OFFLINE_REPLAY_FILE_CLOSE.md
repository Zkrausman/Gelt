---
type: Specification
title: Errcheck burn-down stage 27 offline replay file close
timestamp: 2026-12-08T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 27 offline replay file close

## Behavior

`readBoundedRegularFile` now checks its opened fixture's close result. A close
failure turns an otherwise successful read into `ErrReplayFixtureInvalid`; an
existing read, metadata, or size error keeps its existing classification.
Bounded reading, no-follow path checks, and fixture parsing are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`6de73576f1e5190221a7e3ffe4ddb1b10d833967` reported the ignored close result
in the offline replay regression helper. The helper's safe local capture and
synthetic fixture behavior is documented in
`Offline-Options-Replay-Regression.md`; local recorded captures remain
explicitly unreviewed and non-redistributable. This follows the checked
resource-cleanup policy in `AGENTS.md` (2026-07-27). No providers,
credentials, or trading behaviors are involved.

## Verification

- Focused `go test ./pkg/options/replay -run 'TestLocalCapture' -count=1`
  passed.
- Full `go test ./...`, `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed on local Go 1.26.8.
- The pinned golangci-lint v2.15.0 patch check reported 0 new issues.
- Uncapped errcheck inventory dropped from 84 to 83 findings.
- Four bounded 3-second pricing/risk fuzz targets passed: Greeks invariants,
  vertical spread payoff bounds, iron condor payoff bounds, and descriptive
  portfolio risk limits.
- Local pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 for 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 module advisories it reports as not called. Hosted CI on Go 1.26.11 is
  authoritative.
- `go.mod` and `go.sum` are unchanged.

## Changed files

- `pkg/options/replay/replay_test.go`
- `docs/specs/ERRCHECK_STAGE_27_OFFLINE_REPLAY_FILE_CLOSE.md`
