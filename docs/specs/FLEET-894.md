---
ticket: FLEET-894
issue: 797
base: a04e47589e825d27e28a38d6ecae76a02924ec33
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Audit a synthetic order batch

Run `gelt-barbell-paper --audit-presubmit /absolute/private/batch.json`.
The command reads one local synthetic fixture and writes one canonical JSON
line. Only `APPROVE_DRY_RUN` exits zero. A refusal prints the verdict and
exits nonzero. Invalid input exits nonzero with no JSON. The result grants
no authority to trade, unlock, spend, release a hold or clear a breaker.
The command uses no transport, credentials, runtime account, journal or clock.

## Example

Use an owned, single-link 0600 file up to 4 MiB in a private 0700 directory
with safe ancestors. Preserve field order. Whitespace may vary. The existing
canonical decoder rejects extra, missing, duplicate and reordered fields.

```json
{
  "schema":"gelt.synthetic.presubmit.v1",
  "tier3_locked":true,
  "breaker_latched":false,
  "at":"2025-07-02T21:00:00Z",
  "free_cash":"500.00",
  "positions":[
    {"symbol":"BTC/USD","qty":"0.000207247","available":"0.000207247","price":"100000.000000000"}
  ],
  "book":{"max_age_ms":1000,"quotes":[
    {"symbol":"ETH/USD","ts_utc":"2025-07-02T20:59:59Z","bid":"99.9","ask":"100.1","bid_size":"1","ask_size":"1"}
  ]},
  "orders":[{"symbol":"ETH/USD","side":"buy","qty":"2.000000000"}]
}
```

```json
{"schema":"gelt.synthetic.presubmit_audit.v1","verdict":"APPROVE_DRY_RUN","breaker_latched":false,"priority_exits":[],"tier3_locked":true}
```

## Decision rules

Use UTC and decimal strings. Cash has 2–18 fractional digits, holdings at
least nine, marks and positive order quantities exactly nine. Supply one
net buy or sell per symbol from GLD, QQQ, SMH, TLT, XLE, BTC/USD and ETH/USD.
Use a frozen strategy book with the owner's BTC included in custody. This
audit models gross order quantities and no fills or future fees. ETF orders
require an open NYSE session. New positions require the planner's $100 ETF
or $150 crypto entry size. Unsupported order shapes fail as invalid input.

- `TIER3_UNLOCKED_REFUSED` rejects a false lock. Output always stays locked.
- `OWNER_BTC_FLOOR_BREACH` covers missing custody, less than 0.000207247 BTC
  available or an attempted sale into that floor. Both total and available
  strategy inventory exclude the floor. No short sales are permitted.
- `BREAKER_LATCHED` refuses the batch when cash plus marked strategy units
  is at or below $425.00, including outside trading hours, or the incoming
  latch is set. Carry the returned latch into the next fixture. The auditor
  has no persistent state. Even an empty order array can report a stop.
- `priority_exits` lists the sorted strategy symbols requiring liquidation
  on a stop, or full exits that leave a sleeve empty with no replacement.
  They stay visible on a routine quote veto. They never wait for spread or
  depth. A symbol here conveys no fill, venue eligibility or order approval.
- `STALE_QUOTE` refuses routine activity for a missing required quote or
  any unusable row in the supplied book. Apply the [existing quote
  rules](FLEET-800.md) to the fixture time, including the inclusive
  1–60000 ms age policy. This command takes no spread overrides.
- `STRANDED_CRYPTO_DUST` covers crypto orders or nonzero strategy remainders
  below $10. Check marks and the fresh bid on sales, the ask on buys and
  the exit bid after buying. Truncate sellable units to nine places.
- `RESERVE_CASH_BREACH` covers the $500 allocation. Reserve every buy at
  quantity times ask, keep $50 cash and cap each sleeve at $225 including
  existing holdings. No proposed sale finances a buy or creates headroom
  for a replacement. Exact decimal comparisons precede any display rounding.
- `WIDE_SPREAD_DEFERRED` applies only to routine spreads above 20 basis
  points measured against the midpoint. Trims remain routine.

## Files and evidence

- `internal/barbellpaper/presubmit_audit.go` implements the fixture and verdict.
  `presubmit_audit_test.go` exercises exact budget, floor, dust, latch,
  priority, quote and malformed-input boundaries.
- `cmd/gelt-barbell-paper/main.go` dispatches to `presubmit_audit_cmd.go`
  before other modes. `presubmit_audit_cmd_test.go` checks canonical output,
  failure status, private input, mode isolation and transport and clock traps.
- `docs/specs/FLEET-894.md` records this contract and synthetic evidence.

On Go 1.26.12, the eight focused synthetic tests passed with package
times of 0.014 s for the auditor and 0.006 s for the CLI. The new-findings
lint check passed after limiting quote refusal mapping to the known input
error and propagating unexpected failures.

At `a0f34c26`, a BTC floor refusal hid the GLD exit on a $425 off-hours
stop. The regression test reproduced the omission. The corrected compiled
CLI retains `["GLD"]` and the latch for both missing BTC custody and a
proposed sale into the floor. Both runs still refuse with exit code 1.
