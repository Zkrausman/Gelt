---
ticket: FLEET-808
issue: 630
risk: high
tier3_locked: true
route: ROUTE_SHADOW_ONLY
OwnerBTCFloor: "0.000207247"
---

# Read-only Paper snapshots and offline collar acceptance

## Contract and files

- `cmd/gelt-barbell-paper/main.go` isolates `--fetch-snapshot --state-dir DIR
  --out snapshot.json` from all fixtures. The default remains offline dry-run.
- `state.go` pins a private Linux directory, validates the manifest-bound
  Packet 2 marker before reading the three-key environment and checks for
  changes at every request and before publication. A fresh 0600 file is
  synced, renamed within the pinned directory and followed by directory sync.
- `transport.go` permits only GET under `https://paper-api.alpaca.markets`
  for `/v2/account`, `/v2/positions` and `/v2/orders?status=open`. Direct TLS
  1.2+, no proxy or redirect, 1 MiB body limit, at most three attempts in
  12 seconds per resource. Diagnostics omit response bodies and secrets.
- `snapshot.go` records UTC start time, equity at cents and cash net of
  full open buy notionals or quantity times limit, retaining subcents.
  Reject ambiguous data, unpriced commitments and 50 or more open rows.
  Normalize crypto symbols, keep all distinct pending buys and preserve
  raw long quantities, availability and prices exactly at nine places.
  Only the downstream reconciler subtracts protected BTC.
- `ops/paper/preflight.py` separates approved fetch state from offline
  planning state. `healthcheck.py` checks hash-bound quotes, spread, touch,
  limit claim identity, sleeve copies and matched drift. See the
  [runbook](../../ops/paper/RUNBOOK.md) for packet formats and limits.
  No template, activation, order transport or spending changes.

## Offline evidence

- `transport_test.go` and `snapshot_test.go` use in-process RoundTrippers,
  temporary roots and synthetic credentials. They cover refusals, retry,
  revocation, exact cash, empty lists, publication and planner consumption.
- `ops/paper/test_paper_ops.py` builds the local planner offline and passes
  capped-core mock journal claims to healthcheck with a synthetic clock.
  Expected outcomes are healthy, spread veto, torn claim and drift breach.
- Go 1.26.12 passed all 59 packages without race detection, the six new
  command tests under the race detector and scoped command vet. The shared
  build directory was group-writable, so test state uses a private temporary
  directory under sticky `/tmp`. Production checks are unchanged.
- All 20 ops tests passed, including a $225 ETH limit buy at $100, an
  insufficient reserve, a wide spread, a torn sleeve and recomputed 11 bps
  drift. No credentials, broker access, real producer run or activation.
- Review of `2bffa63f4a22d0657fc7bf5a8af9cc204aef3467` found two false
  healthy results. The correction counts existing sleeve exposure against
  the buy cap and checks available inventory for collared market exits.
  Both reproduced before correction. All 21 ops tests then passed, including
  the planner's $25 remaining ETH budget and rejection of an uncovered sale.

## PR 633 transport retry correction

On top of `777901b`, `transport.go` classifies transient network failures
before discarding the underlying error. Transport and HTTP retries share
three attempts and one 12-second deadline. Each attempt requires fresh
authorization. Refusals, redirects and invalid responses stop immediately.
The in-process `transport_test.go` cases passed with a virtual clock for
EOF, reset, timeout, temporary DNS failure, truncated body recovery,
mixed exhaustion, revoked approval and deadline enforcement. The verbose
run emitted only fixed diagnostics, attempt numbers, timestamps and status.
Go 1.26.12 race tests passed for the command and architecture checks
under the shared lock. Scoped vet and new-findings lint passed.

The focused review of `56e9e13c597de99abb365b122d0d0c0be0e0dc12`
found that a temporary DNS error wrapping its own deadline was refused
despite remaining request time. The new resolver regression reproduced
the failure. After distinguishing that network error from the request
deadline, both locked race packages, scoped vet and lint passed again.
