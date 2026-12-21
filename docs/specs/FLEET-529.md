---
ticket: FLEET-529
scope: read-only offline dashboard
activation: false
---

# Terminal Cobalt

The default dashboard at `/` and `/index.html` uses the Terminal palette,
brand, icons, local JetBrains Mono font, rail and phone dock from FLEET-525
commit `9035c43e80a0345d07c328c8b0df99d34169f961`. Sources replaces the
lookbook's style picker. Keys 1–6 switch views. Explicit legacy theme links
and the detailed `/replay` audit remain available.

## Files and boundaries

- `pkg/server/static.go`, `cobalt.go` and `cobalt.html` serve the dashboard.
  `leaderboard.go` shares the bounded list decoder with two more row types.
- `pkg/server/web/cobalt/` contains terminal.css, terminal.js,
  jetbrains-mono.woff2 and OFL.txt. The page renders locally from Go
  templates. Selection and filtering use the DOM without fetching more data.
- `pkg/server/cobalt_test.go` and `pkg/server/testdata/cobalt.cjs` cover
  route, format and browser behavior.

Only GET is accepted by the dashboard and its assets. No new API, auth,
broker, service, spend, lifecycle or order action. Existing dynamic strategy
API behavior is outside this change. The dashboard never calls it.
Loopback confers no operator authority.

## Inputs

Set optional environment variables before starting `gelt dashboard`.
Each GET reads the configured regular files independently. Empty, missing
and invalid sources have separate states. A saved observation may be stale.
File timestamps cannot prove source freshness. Never commit private exports.

| Variable | Export |
| --- | --- |
| GELT_LEADERBOARD_FILE | FLEET-519 viewer leaderboard v1, 16 MiB maximum |
| GELT_REPLAY_FILE | Synthetic replay v1 with isolated books |
| GELT_TRANSFER_FILE | FLEET-523 daily-transfer/v1, null ranks and NOT_PROVED |
| GELT_ROBUSTNESS_FILE | FLEET-527 strategy-robustness-report.json |
| GELT_SWEEP_FILE | FLEET-520 or FLEET-524 public sweep JSONL, or both concatenated |
| GELT_OBSERVER_STATUS_FILE | Saved attended View fields State, Now, Samples and Gaps. No credentials required |

All other reads are capped at 4 MiB each. Rankings preserve the existing
viewer's scored export order. Net returns at 5 and 10 bp are compared only
within a source, symbol, strategy, dataset and UTC window. A missing or
ambiguous cost is unavailable. No chart is inferred for daily transfers.
Replay balances retain micro-USD and billionths of BTC. Ratios are rounded
in Go. Static policy amounts convey no current balance or spend.

## Verification

Run from the root with the repository Go toolchain, Node 22, local Chrome
and port 8085 free. The browser test launches the dashboard in a disposable
directory with an in-memory DB and no inherited account configuration.

```sh
export GOFLAGS=-p=2 GOMAXPROCS=2
work=$(mktemp -d)
flock /tmp/zack-gelt-heavy-tests.lock go test -p 2 ./pkg/server/...
flock /tmp/zack-gelt-heavy-tests.lock go build -o "$work/gelt" ./cmd/gelt
npm --prefix tests/research-browser ci --ignore-scripts --no-audit --no-fund
node pkg/server/testdata/cobalt.cjs "$work/gelt"
```

The route fixtures cover both public sweep batches, robustness verdicts,
synthetic replay, negative fractions, exact large integers, missing files,
invalid snapshots, method rejection and escaped text. Browser checks use
the public reports and synthetic viewer, transfer and observer rows, then
check all six views with no files. Desktop and 390 px Chrome emulation
provide no physical-device, live-source or deployment evidence.

Local Chrome passed at 1440×900 and 390×844 with populated and empty
inputs. Each run made four loopback GETs (document, CSS, JS, font) with
zero console warnings, errors or out-of-origin requests. The populated
case checked the 50/3 replay value, negative drawdown coordinates,
slippage switching and the nine daily_clock matches in batch one.
