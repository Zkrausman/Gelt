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
holdout has two warmup hours and 3,840 scored hours. Twelve completed
round trips determine average net return with 10 bp adverse fills and
double the 25 bp fee. These deliberately artificial prices exercise the
policy and provide no evidence of investment performance.

`wiring.Replay` uses a fixed v1 policy with no per-bar evidence. The
test matches its 17-bar journal byte for byte against the prefix of a
217-hour `shadowfleet.Spine.Walk` replay. That production callback
supplies the actual state and fills to a separate test-only v2 handoff.
The test uses the repository's unchanged simulated policy, checks five
basis points per fill and uses zero peer correlation for one sleeve.

- Five consecutive hourly policy observations begin at hour 167.
  Fifteen alternating fill sides and seven complete days earn a modeled
  paper promotion at hour 168. The fixture copies the observed BTC units
  into a separate virtual sleeve.
- An injected 16 bp slippage observation against 5 bp modeled triggers
  SLIPPAGE_DRIFT at hour 169. The router halts entries and flattens that
  sleeve to zero while preserving exactly 0.000207247 BTC. Shadow
  observation continues through both clean cooldown bars and returns
  to shadow_active at hour 171.
- Two additional branches start from the same committed promotion.
  They inject synthetic daily return paths with nominal slippage and
  frozen test moments (mean zero, sigma 0.01) solely for stress testing.
  At hour 169, slow loss reaches 14 or fast upside reaches 11.2. Each
  branch flattens immediately, then finishes its two clean daily bars
  at hours 193 and 217. The complete hourly shadow journal is verified.
- Duplicate commits append zero receipts and replay cannot authorize
  another entry. Live targets and an attempted unlock with a grant fail
  closed. A modeled live origin can still demote. No services or orders.

## Verification

On Linux with Go 1.26.12, `go test -race -p 2 -count=1 ./test/shadow_e2e/...`
passed. The isolated race binary built with `go test -race -p 2 -c` ran
under `/usr/bin/time -v` from the package directory with
`-test.run '^TestResearchHandoff$' -test.count=1 -test.v`.
The test took **1.15 s**, process wall time **2.17 s** including race
shutdown and peak RSS **64,248 KiB**. The compiler uses disk scratch.
As in the existing shadow suite, the small runtime fixture journals use
the system temporary directory. An earlier run on disk scratch took
7.44 s and exceeded the five-second test limit.

A separate local race experiment used a temporary Go test overlay to
compare all 217 wiring rows with the stream in each independent run.
They matched. This longer comparison took 19.20 s. The committed
five-second gate compares the 17-bar wiring prefix containing every
fill and checks every streaming row against the persisted shadow journal.

Both independent traces (all streaming journal rows, plans and committed
lifecycle receipts) were byte-identical with SHA-256
`3b70ab5ffa8b6f9e672239e5fe3b526ba37fac605a03adcb4eea709c61d9a144`.
Archcheck passed with M1, M2, W and 17 at zero, L at one, 36/45 reached,
nine existing islands and no new ones. Scoped vet and lint passed.
