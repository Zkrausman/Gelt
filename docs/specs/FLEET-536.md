---
ticket: FLEET-536
scope: offline execution realism
status: review
files:
  - internal/execsim/{feed,model}.go
  - internal/execsim/{feed,model}_test.go
  - cmd/gelt-execsim/{main,main_test}.go
  - docs/specs/FLEET-536.md
---

# Top-of-book execution comparison

The CLI reads supplied JSONL from stdin (4 MiB line limit), writes one result
per accepted record to stdout and counts INVALID_QUOTE and quote_gap on
stderr. No daemon, credentials, orders, live observations or L2 reconstruction.
The source label describes the input format and does not authenticate data.

## Replay

`go run ./cmd/gelt-execsim quotes BTC/USD` accepts one Alpaca latest-quotes
response per line, for example

```json
{"quotes":{"BTC/USD":{"bp":99900,"ap":100100,"bs":1.2,"as":0.6,"t":"2026-01-01T00:00:00Z"}}}
```

Place the resulting gelt.execsim.quote.v1 records in time order in each
decision's quotes array. Minimal input for `go run ./cmd/gelt-execsim simulate`

```json
{"strategy_id":"example","symbol":"BTC/USD","side":"buy","qty":"1/1","ideal_bps":40,"max_participation_pct":1,"latency_quotes":0,"k_bps":0,"taker_bps":25,"quotes":[{"ts_utc":"2026-01-01T00:00:00Z","symbol":"BTC/USD","bid":99900,"ask":100100,"bid_size":1.2,"ask_size":0.6,"source":"fixture"}]}
```

Each independent decision produces a gelt.execsim.shortfall.v1 report.
Supply qty and ideal_bps as decimals or shadowfleet rational strings.
Other amounts use money.Decimal JSON, including quoted recurring fractions.
The first mid is the decision benchmark. The zero-based latency offset
selects the crossing quote. Reject invalid or unordered prefixes without
shifting offsets. An unavailable offset is a gap. No automatic re-fill.
Participation is a fraction in (0,1]. Impact moves the crossed price adversely
by k_bps times filled size / displayed side size. Spread, delay and impact
are signed price differences in bps of the decision mid. Simulated USD fees use executed
notional. Each fee in bps uses decision mid times that leg’s filled quantity. Returns apply to filled units only.

Simulated edge subtracts those costs from ideal. Retention is simulated
edge as a percentage of nonzero ideal, otherwise null. A flip requires
positive ideal and negative simulated edge. An optional nested Paper receipt
such as `"paper":{"price":100400,"qty":0.1,"fee_usd":25.1}` must be matched
by the caller to this decision and include its own actual fee, even if zero.
Actual edge uses that price and fee rate. Drift is simulated minus actual
edge, positive when Paper underperforms. Both fields are null without a receipt.

Reader.Latest requires injected transport and fences GET to the exact HTTPS
crypto latest quotes endpoint. Redirects are refused. Three attempts maximum,
15 seconds each within 50 seconds, with jitter and Retry-After on 429/503.
Only numeric provider codes enter failure logs.

## Offline evidence

Focused standard and race tests passed for both packages with Go 1.26.12.
TestSlice and TestFlipAt55Bps check 0.6 BTC at 100100, 150.15 USD fee, 0.4 remainder and a
40 to -15 bps flip after delay. TestLatest and TestFence use injected
responses and pre-dial refusals. TestPipeline includes the existing synthetic
zero-size quote as a rejection case. Full and hosted receipts belong in the PR.
