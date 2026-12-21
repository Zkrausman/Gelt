---
ticket: FLEET-531
scope: virtual daily shadow books
activation: false
---

# Shadow fleet

Only internal/shadowfleet, cmd/gelt-shadow-fleet and this spec change.
One process owns its state directory. No broker, orders, credentials,
service changes or activation. Synthetic fills in both modes.

## Inputs and operation

From the checkout root on Linux with a private output directory separate
from both input directories, run the offline command as follows.

```sh
go run ./cmd/gelt-shadow-fleet -mode replay -tape "$TAPE" -sha256 "$SHA256" -state "$STATE"
```

CSV header is `symbol,t,o,h,l,c,v`. JSON is an array of the same fields as
strings. Use UTC midnight bar starts such as 2024-01-01T00:00:00Z and plain
nonnegative decimals (up to 18 digits either side). The common interval
runs from first to last timestamp. Equal duplicate records collapse.
Conflicting duplicates fail. The optional initial digest check and automatic
persistent SHA-256 pin bind replay to the exact file. Use new state for a
different tape or mode.

Copy one of the five version 1 examples in cmd/gelt-shadow-fleet/manifests
into the directory selected by -manifests and give it a new strategy_id.
Restart to load changes. Each ID pins the manifest bytes once journaled.
Malformed files and duplicate IDs are quarantined. Cobalt supports 64 books.
Each rules element specifies its own symbol. pkg/rules only accepts hourly
BTC. The merged pkg/strategies daily v2 and fixed v3 compilers cover EMA,
SMA and breakout. One or two distinct symbols share initial capital equally
within an ID, then drift with no cash transfers or annual reset.

Live-forward is an owner-gated mode. One public Alpaca crypto daily GET
per needed pair serves all books, without credentials or redirects.
At startup and 00:00 UTC collect through yesterday, retry missing days
after one minute and never advance past gaps. A new ID primes from 152
days before its first eligible open (next UTC midnight). Backfill simulates
missed bars and implies no execution. A page token or malformed bar leaves
a gap. No pagination beyond 10,000 days. HTTP failures log numeric provider
codes only. Four attempts, 15 seconds each within 65 seconds, with jitter
and Retry-After on 429/503. Permanent HTTP failures terminate the process.

## Accounting and recovery

Signals at open D see through D−2. Each leg tags its own trailing 60-day
return through D−2 with strict ±15% thresholds. All-in or flat, $10
minimum, adverse slippage, fees deducted from receipts. Round receipts
down to billionths of asset or millionths of USD. Turnover is cumulative
gross USD. Drawdown is the maximum fraction below peak daily equity.
Check open value loss against fees, slippage and dust, then reconcile cash
plus basis against initial plus realized, and marked value against total PnL.

A directory lock excludes concurrent writers. Each ID.jsonl line commits
one day including all legs, fills and a digest of resulting state. Sync
before publishing. On restart discard only a torn final line, regenerate
every complete receipt and restore signal history before advancing. A
mismatch halts that ID. ID.json and fleet.export.json are replaceable
snapshots written via synced temp files, rename and directory sync.
Keep fleet.source.json and ledgers together. The state directory is trusted.

For offline replay only, point GELT_REPLAY_FILE at fleet.export.json.
Cobalt accepts gelt.synthetic.replay.v1 with gelt.synthetic.lifecycle.v1,
a global_stop boolean, explicit Gaps and Transitions, and a one-to-one
join of Books[].Proof.Strategy to Lifecycle.Strategies[].strategy_id.
Stage and Reason display text. The reader does not interpret mode or Fleet.
The projection shows freshness, USD millionths and BTC billionths. Paper, reservations
and unsupported quantities stay unavailable. The Fleet extension and CLI
summary retain full native leg balances as exact rational strings. Current
means through the requested closed bar at collection, never a heartbeat.

Forward mode writes only fleet.forward.json as its consumer export.
FLEET-538 can use internal/shadowfleet/testdata/forward-gap.json, a
mocked gelt.shadowfleet.forward.v1 example with current BTC and gapped
ETH and AB. Compare expected_bar_ts with each state’s bar_ts (UTC day
starts). Source.Enrolled holds the first eligible open per ID. All
balances are virtual. No synthetic lifecycle or replay envelope is emitted.
The existing replay reader rejects this fixture with HTTP 422.

## Evidence

`go test -p 2 ./internal/shadowfleet/... ./cmd/gelt-shadow-fleet/...` and
the race variant passed. Fixtures cover a five-book 185-day synthetic
replay, duplicate bars, sub-cent imbalance, a committed buy ahead of a
broken snapshot with a torn next line, byte-identical recovery, corrupt
complete lines, missing ETH, mocked HTTP, enrollment and independent catch-up.
A separate synthetic CSV CLI run rendered all five IDs through the existing
Cobalt handler with an ephemeral Go test overlay. No provider probe.
