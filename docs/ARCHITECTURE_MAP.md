# Gelt architecture map

Linux snapshot at `a74835a` after Stage 2 pruning. Begin with [AGENTS.md](../AGENTS.md).
For an offline trace, follow `cmd/gelt-shadow-fleet` with `-spine` into
`internal/wiring` and compare the assertions in `test/shadow_e2e`.
Import reachability measures source dependencies. It says nothing about
running services, account state, qualification or permission to launch.

## Eight command roots

Six commands build by default on Linux. Two require explicit tags.

| Directory | Build | Responsibility |
| --- | --- | --- |
| `cmd/gelt-shadow-fleet` | Default | Daily replay or forward observation. Only replay supports the integrated `-spine` path. |
| `cmd/gelt-qualify` | Default | Evaluate a pinned offline holdout from stdin. |
| `cmd/gelt-books-fixture` | Default | Exercise a disposable synthetic account and book journal. |
| `cmd/gelt-execsim` | Default | Transform offline quote and decision JSONL into fill and shortfall estimates. |
| `cmd/gelt-lifecycle` | Default | Evaluate an offline fleet export and record lifecycle decisions. |
| `cmd/gelt-attended` | Default | Public-bar observation and local observer UI, including the headless BRK150 mode. |
| `cmd/gelt-btc-paper` | `-tags=gelt_btc_paper` | Guarded BTC Paper adapter and supervised window. No launch implied. |
| `cmd/gelt-openai-costs` | `-tags=gelt_openai_costs` | Standalone provider cost report reader. No spending authority. |

BRK150 is a strategy. The `--headless-brk150` switch
lives in `cmd/gelt-attended/headless_linux.go` and uses `internal/brk150`.
There is no standalone `gelt-brk150` command. The opt-in tags above are
also used by `ops/security/build_release.sh`.

## Four pillars and their handoffs

1. **Research and qualification.** `research/datalake` validates tapes.
   `research/intake` emits candidate packets. `pkg/rules` compiles them,
   and `pkg/backtest` supplies deterministic offline evaluation.
   `research/campaigns` and `research/stress` hold experiments and synthetic shocks.
2. **Strategy books and execution simulation.** `internal/shadowfleet`
   shares daily inputs across isolated strategies. `internal/execsim`
   checks quote-driven fills and shortfall. `internal/books` owns a
   separate synthetic journal used by the fixture command.
3. **Risk and lifecycle.** `pkg/risk` checks spot proposals and closes.
   `internal/lifecycle` evaluates stages and sleeve allocations with
   Tier 3 locked. Missing qualification evidence keeps the replay in shadow.
4. **Persistence and visibility.** `pkg/store` persists bars, fills, books
   and receipts in SQLite. `pkg/notify` routes redacted events. The read-only
   Cobalt handler in `pkg/server` reads the fleet export, lifecycle snapshot
   and alert audit. `internal/money` separates exact values from wire decimals.

The integrated replay accepts up to 20 paired BTC and ETH days and two
single-symbol strategy IDs. It validates simulated fills and risk before
persisting a step, then renders Cobalt in process. Failed runs can leave
partial outputs. Use fresh state for each run. See [Wave 3](specs/Wave-3-Spine.md).

## Verification and operations

| Start here | What it checks or supplies |
| --- | --- |
| `test/shadow_e2e` | Daily integration plus separate five-minute wire, restart, gap, floor and Stop invariants. |
| `test/archcheck` | Merge-base comparison of exact-money, wire, retry, execution and import boundaries. |
| `test/chaos_soak` | Synthetic crash, spread, stale observations, ledger restart and duplicate/conflict checks. |
| `ops/verify_all.sh` | Offline verification runner. Follow its locking instructions. |
| `ops/security` | Cached release builds, checksums, license fingerprints and committed-source policy checks. |
| `ops/fleet` | Archive drills and read-only forward health tooling. |
| `ops/monitoring` | Example metrics and alert rules. No installed endpoint is implied. |

## Unreached packages at the snapshot

The eight roots reach **29 of 47 packages (61.7%)** under `internal/` and
`pkg/`. The remaining 18 include test-only packages. The table uses paths
relative to module `gelt`. The labels are maintenance recommendations.

- **WIRE_INTO_SPINE** marks a concrete integration opportunity with an
  existing fleet data type or operator boundary. It grants no authority.
- **LEGACY_CANDIDATE** marks separate review outside the composition root.
  Retain test assets and safety history. No label authorizes deletion.

| Package | Classification | Evidence and disposition |
| --- | --- | --- |
| `internal/accounting` | WIRE_INTO_SPINE | Replay ordered fills for lot and book reconciliation after persistence. |
| `internal/aismoke` | LEGACY_CANDIDATE | Exchange and reservation smoke runner with no production importer. |
| `internal/aistage1` | LEGACY_CANDIDATE | One-shot Stage 1 evidence and preparation. Preserve history, never rerun. |
| `internal/bench` | LEGACY_CANDIDATE | Test-only Go benchmarks. Keep performance budgets outside binaries. |
| `internal/metrics` | WIRE_INTO_SPINE | Exporter accepts feed and book snapshots. Require a private access boundary before exposure. |
| `internal/observer` | LEGACY_CANDIDATE | Isolated unexported publication fence. The attended command owns its own session. |
| `internal/proptest` | LEGACY_CANDIDATE | Test-only fuzz properties for money, rules and bars. Keep as tests. |
| `pkg/agent` | LEGACY_CANDIDATE | Antigravity client imported only by the unreached orchestrator in production. |
| `pkg/ai` | LEGACY_CANDIDATE | Separate crypto shadow and budget machinery. Preserve ledger and recovery tests. |
| `pkg/options/replay` | LEGACY_CANDIDATE | Test-only pricing and payoff regressions. Keep synthetic fixtures. |
| `pkg/orchestrator` | LEGACY_CANDIDATE | Dispatcher depends on the agent client. No production caller imports it. |
| `pkg/portfolio` | WIRE_INTO_SPINE | Evaluate only the exact PlanDrift dry-run API against marked holdings and reserve limits. |
| `pkg/reportdir` | LEGACY_CANDIDATE | Saved report bundle loader. Cobalt consumes explicitly configured files. |
| `pkg/sentiment` | LEGACY_CANDIDATE | Reddit provider and scorer have no production importer. |
| `pkg/server/auth` | WIRE_INTO_SPINE | Standalone operator guard registers no routes. Consider before any separately approved operator surface. |
| `pkg/strategies/offlinefixture` | LEGACY_CANDIDATE | Synthetic spot-bar validator used by property tests. Keep test-only use. |
| `pkg/telemetry` | LEGACY_CANDIDATE | The Thneed backend imports thesis. No production importer. |
| `pkg/thesis` | LEGACY_CANDIDATE | Journal imported only by unreached portfolio and telemetry in production. |

The owner has authorized future FLEET-582 work separately. It contributes
no edges to this baseline. Recount after changes land. Never add blank
imports to mask gaps or use `testdata/wiring_debt.txt` to waive new ones.

## Owner and editing boundaries

- Stay within ticket paths. Treat historical commands in old specs as
  history. Preserve existing tests, approval files and CI protections.
- Leave running services, private Paper state, credentials and account
  access alone. Paper actions, paid calls and launches require applicable
  authority. Tier 3 and real-money trading remain locked.
- Preserve the 0.000207247 BTC floor, $100 monthly gross cap and $90 local
  cutoff. Stop and expiry block grants. Reconcile outstanding orders and
  uncertain holds before release. Never infer readiness from green tests.
