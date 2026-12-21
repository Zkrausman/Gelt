# Gelt engineering guide

Run repository commands from the checkout root (`git rev-parse --show-toplevel`).
Zack owns Gelt. Delegated engineers may assign, approve, branch, open PRs
and merge Tier 1/2 changes after independent review and exact-source CI.
Respect narrower ticket authority and keep unrelated work intact.

## Trading authority

- Tier 1 (active) covers offline fixtures, deterministic replay, backtests,
  pricing/Greeks and dry-run strategy/risk runners. Label evidence accurately.
- Tier 2 (active) authorizes Alpaca Paper account reads, options chains,
  order submission, status polling, cancellation, shadow journals, strategy
  and risk runners, and Paper UI wiring.
- Every account/order client must validate exactly `https://paper-api.alpaca.markets`
  (optional `/v2` and trailing slash). Reject live, alternative or ambiguous
  endpoints. Keep .env credentials private. Never log secrets.
- Tier 3 (locked) prohibits real money, live accounts, live orders and `https://api.alpaca.markets` until Zack explicitly upgrades this file.
  Never introduce a live fallback or weaken risk or circuit breakers.

## Spend and Paper safety

- Preserve the $100 monthly gross cap and $90 local cutoff. Readiness
  grants no paid calls. Require separate authorization for spend or launch.
- Stop or expiry prevents new grants. Neither cancels outstanding GTC
  orders nor releases uncertain holds. Reconcile original order identity,
  terminal status, fills, fees and account before releasing a hold.
- Preserve the owner's 0.000207247 BTC floor. Never sell reserved inventory.
- Alpaca USD crypto pairs have a $10 minimum (quantity = 10 / USD price).
  A buy of 0.001 BTC with a ~0.25% fee netted in BTC yields ~0.0009975 BTC.
  Reconcile actual fees and available quantity before sizing a sale.
- Before coding a fix for an external API failure, capture the raw HTTP
  status and sanitized error body and check current vendor documentation.
  See [Alpaca crypto](https://docs.alpaca.markets/us/docs/crypto-trading-1).
- API retries: idempotent reads use 10–15s timeouts and bounded exponential backoff with jitter (honor `Retry-After` on 429/503 within the deadline); log sanitized failure class/status and short body. Retry order POSTs only with the same `client_order_id` and safe reconciliation; fail fast on non-transient 4xx or safety violations, and log exhaustion without blocking unrelated lanes.

## Engineering invariants

- Protect shared metrics and caches with `sync.RWMutex`. Reuse one DB_PATH
  SQLite connection (`SetMaxOpenConns(1)`), never a pool per request.
- Production telemetry reflects actual state. Use `log/slog` JSON on stdout.
  Keep `go:embed` dashboard IDs broker-status, buying-power, latency,
  vix-level, regime-status, daily-cap, shadow-pnl and shadow-winrate.
- Keep pkg/backtest Engine and Result deterministic and entirely offline.
  Exclude the tested point from DetectAnomaly's rolling Z-score window.
  Drawdown downgrades SignalBuy to SignalHold. Preserve SignalSell liquidation.

## Linux delivery

Follow [.agents/skills/ticket-delivery/SKILL.md](.agents/skills/ticket-delivery/SKILL.md).
Update docs/specs/ with YAML frontmatter, scope, changed files and evidence.
Review the full diff. Inspect output and exit codes. Fix and rerun failures.

- Go 1.26.0 minimum, CI Go 1.26.12. Run `GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp go test -p 2 ./...` for local worktrees (`-buildvcs=false` avoids linked-worktree VCS stamp errors; disk `GOTMPDIR` avoids `/tmp` tmpfs failures). Cap host concurrency at `<=3` Go + `1` Python/MC builders.
- Delivery requires `golangci-lint run` (v2.15.0, new findings gate),
  `govulncheck ./...` (v1.10.0, default text mode), `go test -race ./...`,
  `go vet ./...` and `go build ./...`. Review and document pin changes.
- Keep Linux V2 tests/build/smoke, scientific and applicable protected-browser
  gates. Preserve legacy Windows assertions and failures. Never bypass
  protections or change admin, access or billing settings.
- `./gelt.exe test-suite` requires separate operational authorization.

## Read on demand

- [.context/architecture.md](.context/architecture.md) and [.context/product.md](.context/product.md)
- [Paper window and Stop](docs/specs/FLEET-495.md)
- [Offline operator](skills/gelt-operator/SKILL.md) and `./gelt.exe help offline`
  for supplied/synthetic CSV work.
- [V2 rules](v2/AGENTS.md) apply only inside v2/. See [setup](v2/README.md)
  and [.github/workflows/v2.yml](.github/workflows/v2.yml) for Node.js 22.
