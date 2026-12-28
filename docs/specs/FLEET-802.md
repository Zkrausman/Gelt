---
ticket: FLEET-802
issue: 614
scope: Linux offline compiled four-pillar chaos soak
files:
  - test/shadow_e2e/four_pillar_barbell_soak_test.go
  - test/shadow_e2e/four_pillar_barbell_soak_helpers_test.go
  - docs/specs/FLEET-802.md
---

# Four-pillar barbell soak

`TestFourPillarBarbellChaosSoak` builds three commands once. The existing
compiled shadow-fleet driver calls main under a virtual July 5, 2025 UTC
clock. Lifecycle and barbell-paper run as standalone binaries. All three
inherit race instrumentation in the race run. The timer covers fixture
generation, all child processes and the parallel join after compilation.

The helper file builds synthetic inputs and checks balances and responses.
Each case gets private temporary directories and regular 0600 fixtures.
Only the in-process scripted Paper transport handles simulated requests.
No credentials, network, real tapes, Holdout data or production changes.

## Fault matrix

| Pillar | Injection and required evidence |
| --- | --- |
| Forward | Both lowvol selectors advance from warmup to BTC, GLD and a TLT rotation. A July 3 crash latches the breaker through a rebound. Independent fixed and invvol reruns match SHA-256 and bytes. Stale ETF and malformed crypto preserve both files. Every receipt stays Tier 3 locked, shadow only and NOT_QUALIFIED. |
| Lifecycle | Fleet evaluation binds both hashes to HARD_BREAKER demotions. Lifecycle route previews test the next bar after promotion for slow CUSUM, fast break, drawdown and slippage. The fill audit distinguishes 10 from 11 bps and supplies the latter excess to replay evidence. Only the failing sleeve flattens, its identity survives restart and live allocation is refused. The standalone verifier also exercises 150 sequences. |
| Paper | Single-cycle replays cover complete, torn and empty reservations. A matching submission reply must remain unused after an ambiguous lookup. A pending crypto buy also blocks a new ID on the next bar. Integer Retry-After and 502/503/504 recover. 500/302 hold. At 24 hours the receipt is refused. At the July 3 early close, July 4 holiday and July 5 weekend only crypto proceeds. |
| Capital | Forward checks exact $425.000001 and $425.00 marks despite equal displayed cents. Paper rejects sub-cent balances, rebalances at $425.01 and prioritizes flatten at $425.00. Independent debits preserve $50 with no same-bar sale proceeds. A $9 residual defers and full BTC exits retain exactly 0.000207247 BTC. |

## Local verification

Go 1.26.12 on Linux with GOMAXPROCS=2, -p 2 and serialized heavy checks.
All 16 parallel cases passed in both modes. Package times include builds
and Go test overhead. The soak budget excludes the one-time builds.

| Command after `go test -p 2` | Soak | Package |
| --- | ---: | ---: |
| `-v -run TestFourPillarBarbellChaosSoak ./test/shadow_e2e` | 3.089557579 s < 5 s | 6.714 s |
| `-v -race -run TestFourPillarBarbellChaosSoak ./test/shadow_e2e` | 9.654128547 s < 15 s | 15.163 s |
| `-race ./test/archcheck` | — | 5.244 s |

Scoped lint, vet and builds of the three entry points passed. Full repository
gates remain with hosted CI. This synthetic evidence grants no trading,
deployment or qualification authority.
