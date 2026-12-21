---
ticket: FLEET-576
title: Wave 3 shadow fleet integration
scope: Tier 1 synthetic replay
risk: high
activation: false
status: offline-verification
---

# Wave 3 shadow fleet integration

## Run and inspect

From the checkout root on Linux, use a fresh private state directory.

```sh
state=$(mktemp -d)
go run ./cmd/gelt-shadow-fleet -mode replay -spine -state "$state" \
  -manifests test/shadow_e2e/testdata/manifests \
  -tape test/shadow_e2e/testdata/bars.json
```

The command prints the read-only Cobalt `GET /api/state` JSON through an
in-process request. There is no listening socket. Existing ordinary replay
and forward modes retain their own behavior. The integrated mode rejects
forward inputs and accepts 1–20 paired daily BTC/USD and ETH/USD JSON bars
(up to 1 MiB) with two independent single-leg strategy IDs. The optional
`-sha256` pin must match the original bytes.

Only a successful run yields a console. An interrupted or failed run can
leave a partial `spine/` directory of diagnostic files and committed rows.
Use a fresh directory for another run. There is no cross-engine atomic
commit, resume, service activation, broker access, grant or paid call.
Context cancellation or expiry stops replay. Tier 3 remains locked.

## Data path and changed files

- `cmd/gelt-shadow-fleet/main.go` and `main_test.go` select and exercise
  the integrated path, reject wrong pins and forward mode, and preserve
  the stock replay interface.
- `internal/wiring/replay.go` uses shadowfleet's shared feed and existing
  daily rules compiler. The public engine returns terminal state only.
  Each observation therefore runs a chronological prefix. Work grows
  quadratically and is bounded by 20 ticks. Each prior journal must be a
  byte prefix of the next. The final run reads the original pinned tape.
  The full tape digest identifies the lifecycle series. No future bar
  enters an earlier decision. The local router records daily digests,
  feed gaps and breaker events. Lifecycle owns promotion and demotion
  events. Missing qualification evidence holds both strategies in
  `shadow_active` with the full lifecycle reserve in cash.
- `internal/wiring/ledger.go` derives a synthetic bid and ask around the
  daily open using the configured slippage, with sufficient size for one
  fill. The effective taker rate reflects shadowfleet's gross-cash fee
  after quantity truncation. Execsim measures costs against zero ideal
  alpha. Price, quantity, fee and slippage must match the journal exactly.
  These are synthetic attribution diagnostics, with no observed quote,
  Paper receipt or realized alpha claim. Exact shortfall and stress results
  are in `diagnostics.jsonl`. Each step and lifecycle receipt is written
  through one WAL FleetStore in `fleet.db`. Book readback must match before
  the console can expose the fleet export and lifecycle snapshot.
- `internal/wiring/risk.go` retains one governor across ticks. Its aggregate
  USD portfolio includes one separately marked 0.000207247 BTC owner lot
  outside the virtual books. The 1.0 spot limits, 500 bps daily loss and
  1500 bps drawdown limits apply to this synthetic replay. The governor
  evaluates simulated proposals at open marks and observes closes with
  fees and slippage included. A scaled or rejected proposal stops the
  pipeline before that step reaches SQLite. No governor decision can
  authorize an order. Three stress shocks run per close.
- `test/shadow_e2e/replay_test.go`, `testdata/bars.json` and
  `testdata/manifests/{btc,eth}.json` under the test directory exercise
  20 paired days with a three-observation warmup. Stock strategy windows
  are unchanged. The test uses a temporary SQLite file and checks the
  real router audit, redaction, read-only Cobalt routes and WireDecimal
  values. Slashes remain legitimate in symbol names. Recurring ratios
  remain private to exact diagnostics.
- `scripts/diff_guard.py`, `testdata/wiring_debt.txt` and
  `test/shadow_e2e/test_guard.py` check the committed Linux import graph
  from eight explicit command roots with both optional command tags.
  Each revision resolves its own dependencies in an isolated checkout.
  The guard prints every unreachable package at the Git merge base and
  rejects every newly unreachable package, including listed entries.
  The manifest is limited to three non-comment entries. Duplicates,
  stale entries and additions to an existing list also fail. The guard
  fails closed if either graph cannot be evaluated.

## Evidence and limits

The focused command below took 1.293 seconds locally with warm build
caches and uncached tests. A standalone E2E process used about 23 MiB peak
RSS. The Go compiler uses disk GOTMPDIR. Synthetic test data uses a private
system temporary directory, which is tmpfs on this host. Timings depend
on filesystem sync latency and build cache state.

```sh
GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 \
  go test -p 2 -count=1 ./test/shadow_e2e/... ./internal/wiring/... ./cmd/gelt-shadow-fleet/...
python3 scripts/test_diff_guard.py
python3 test/shadow_e2e/test_guard.py
```

All three checks passed. Both day-five buys persisted at exact quantities
0.958655287 BTC and 95.865528774 ETH, with 40 equity points and 40
lifecycle receipts. The test also covers cancellation, expiry, feed gaps,
a breaker trip and an unrepresentable drawdown. FleetStore v1 binds one
symbol to one strategy ID and rejects recurring decimal columns. A
single-ID two-leg A/B book cannot be carried losslessly. The adapter
rejects it and never rounds a recurring field for storage.

The merge base at `f4eb799` has 20 unreachable packages. The candidate
has 18 inherited ones and zero new ones. Wiring Cobalt makes `gelt/pkg/server`
and `gelt/pkg/health` reachable. The manifest is empty. Inherited packages
remain visible without requiring waivers or changing those packages.
Committed fixture graphs cover divergent branches, dirty checkouts, local
module replacements, an unavailable base graph and manifest limits.

```sh
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

## Correction after review of adc2972

At day seven, setting the BTC low and close to 8000 generated a 5/21
drawdown. The storage conversion rejected it before the governor could
report the portfolio loss. The regression reproduced that failure on the
reviewed source. Both drawdowns now pass through the finite storage check
after the governor and before lifecycle or SQLite writes. The corrected
CLI exited 1 with `TRIP_BREAKER DAILY_LOSS`, logged one critical breaker
alert and retained only 12 equity points and 12 receipts through day six.
A 10400 close still fails exact storage without a breaker. Focused tests
passed in 1.700 seconds and focused lint reported zero findings.
