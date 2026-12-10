# Contributing to Gelt

Gelt is a Linux-supported Go project with deterministic offline analysis and an
Alpaca paper-only brokerage tier. The V2 workspace is execution-disabled; live
and real-money endpoints remain locked.

## Before you start

- Read the [project README](README.md), [agent and contributor guardrails](AGENTS.md),
  and [developer onboarding](docs/ONBOARDING.md).
- Check the [architecture context](.context/architecture.md) and the relevant
  specification under [`docs/specs/`](docs/specs/) before changing a subsystem.
- Keep supplied and synthetic results labeled accurately. They do not establish
  market-data authenticity, profitability, or operating readiness.

## Scope and safety

- Tier 1 work covers offline and synthetic inputs, deterministic analysis, and
  explicitly disclosed local observation journaling.
- Tier 2 is Alpaca paper-only. Paper clients must reject every live, alternative,
  or ambiguous endpoint and must not log credentials.
- Tier 3 real-money operation is locked. Do not add a live fallback or weaken
  risk and circuit-breaker protections.
- Keep `pkg/backtest` offline and deterministic. Do not turn V2's disabled order
  controls into an execution path.

## Make and verify a change

- Keep a change focused and preserve unrelated work. Avoid new dependencies,
  generated artifacts, and changes to repository protection settings unless the
  scope explicitly calls for them.
- Add or update deterministic tests for behavior changes. New features must
  update their applicable specification under `docs/specs/`.
- Run checks from the repository root. Required Go delivery checks include
  `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...`,
  `golangci-lint run`, and text-mode `govulncheck ./...`. Changes under `v2/`
  also use the Linux Node 22 test, build, smoke, import, and applicable browser
  gates described in [AGENTS.md](AGENTS.md).
- The `./gelt.exe test-suite` integration command requires separate operational
  authorization; ordinary source changes do not imply permission to run it.

## Open a pull request

Use a narrow title and describe what changed, why, the relevant boundaries, and
the exact checks run. Review the complete diff for unrelated files, credentials,
private data, and unsupported claims. Code-health titles use `🧹`; performance
titles use `⚡`; security titles use `🔒`. Wait for independent review and all
required checks on the exact pull-request head before merging.
