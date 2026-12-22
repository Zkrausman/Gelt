---
ticket: FLEET-595
base: e3c59e84e04305cc6aee8fec841385b20297a3f5
scope: synthetic shadow handoff tests only
native_acceptance: NOT_PROVED
tier3_locked: true
activation: false
---

# Research handoff simulation

## Boundary

Native acceptance remains **NOT_PROVED**. The v1 qualifier requires a
native-rights BTC/USD hourly registry configuration. The v5 candidate
returns `native_config_required`. Using the unchanged repository native
config as a negative control reaches `invalid_native_tape` on a pinned,
explicitly synthetic tape. ReadDossier rejects the synthetic manifest
at provenance validation, before opening its tape. No synthetic input
was relabeled native. No positive native dossier handoff is established.

## Synthetic mechanics

`test/shadow_e2e/research_handoff_test.go` and this spec are the only
changes. All invented data is in memory or under independent temp roots.
The test compiles one hourly v5 Donchian candidate. Its separate synthetic
holdout has two warmup hours and 2,160 scored hours. Twelve completed
round trips determine average net return with 10 bp adverse fills and
double the 25 bp fee. These deliberately artificial prices exercise the
policy and provide no evidence of investment performance.

`wiring.Replay` uses a fixed v1 policy with no per-bar evidence. The
test matches its 17-bar journal byte for byte against the prefix of a
171-hour `shadowfleet.Spine.Walk` replay. That production callback
supplies the actual state and fills to a separate test-only v2 handoff.
The test uses the repository's unchanged simulated policy, checks five
basis points per fill and uses zero peer correlation for one sleeve.

- The final five consecutive hourly observations begin at hour 167.
  Fifteen alternating fill sides and seven complete days earn a modeled
  paper promotion at hour 168. The fixture copies the observed BTC units
  into a separate virtual sleeve.
- An injected 16 bp slippage observation against 5 bp modeled triggers
  SLIPPAGE_DRIFT at hour 169. The router halts entries and flattens that
  sleeve to zero while preserving exactly 0.000207247 BTC. Shadow
  observation continues through both clean cooldown bars and returns
  to shadow_active at hour 171.
- Duplicate commits append zero receipts and replay cannot authorize
  another entry. Live targets and an attempted unlock with a grant fail
  closed. A modeled live origin can still demote. No services or orders.

## Verification

On Linux with Go 1.26.12, `go test -race -p 2 -count=1 ./test/shadow_e2e/...`
passed. The isolated race binary built with `go test -race -p 2 -c` ran
under `/usr/bin/time -v` from the package directory with
`-test.run '^TestResearchHandoff$' -test.count=1 -test.v`.
The test took **1.02 s**, process wall time **2.04 s** including race
shutdown and peak RSS **61,996 KiB**. The compiler uses disk scratch.
As in the existing shadow suite, the small runtime fixture journals use
the system temporary directory. An earlier run on disk scratch took
7.44 s and exceeded the five-second test limit.

Both independent traces (all streaming journal rows, plans and committed
lifecycle receipts) were byte-identical with SHA-256
`827efadd4a67db260a304361c91df704d9c3e6e5ecdf62e9887475dfe7d946d5`.
Archcheck passed with M1, M2, W and 17 at zero, L at one, 36/45 reached,
nine existing islands and no new ones. Scoped vet and lint passed.
