---
ticket: FLEET-924
issue: https://github.com/Zkrausman/Gelt/issues/852
base: 6b536dcc06cc9f6681d67216d3d2566bbd1eb956
scope: Tier 1 synthetic 11-GICS ETF forward shadow
tier3_locked: true
route: ROUTE_SHADOW_ONLY
holdout_accessed: false
---

# Check synthetic ETF targets

Run from the repository root with synthetic snapshots only.

```sh
go run ./cmd/gelt-shadow-fleet -op simulate-gics11-forward -source synthetic \
  -frame 2025-09-10,500,275,XLK=112.51,BIL=112.49 \
  -frame 2025-09-11,425,275,GLD=225 \
  -frame 2025-09-12,501,275,SPY=225
```

Each frame supplies a UTC date (YYYY-MM-DD), total account equity, settled
cash including reserve before allocation, and zero to two distinct ETF
targets. Use unsigned USD amounts with up to 18 whole digits, no leading
padding and at most two decimal places. Dates must strictly increase.
The entire run requires exactly one explicit `-source synthetic`, including
dates on or after 2025-09-11. There is no file, tape, historical, observed
forward, credential or broker input. The source is a caller declaration.

Only XLB, XLC, XLE, XLF, XLI, XLK, XLP, XLRE, XLU, XLV, XLY, GLD, IEF,
TLT, BIL and SPY are allowed. Each target must be at least $100.00.
The whole proposed book must fit $225.00. Cash cannot exceed equity or
start below $50.00. Active allocations must leave at least $50.00 in cash.

The peak starts at $500.00. Equity at or below $425.00 or 85% of peak
halts the companion through the last frame. Validate symbols, amounts and
the cap even when halted. Report the request but target zero and retain
all cash on every halted frame. Only the peak and halt carry between
frames within one invocation. Each frame replaces the entire proposed
book. The companion does not infer fills, settlement, returns or continuity
between invocations.

## Output and evidence

A valid run writes one deterministic `gelt.gics11.forward.v1` JSON receipt
to stdout with `NOT_QUALIFIED` status, the locked route, source, limits
and ordered frames. In the example the first frame allocates $225.00 and
leaves $50.00. Both later frames allocate zero and leave $275.00. Invalid
input exits 1 without a partial receipt. No state, network calls, orders,
activation, promotion or spending authority result.

- `cmd/gelt-shadow-fleet/main.go` dispatches the dedicated operation.
- `cmd/gelt-shadow-fleet/gics11_companion.go` validates frames and exports JSON.
- `cmd/gelt-shadow-fleet/gics11_companion_test.go` checks all 16 symbols,
  cent boundaries, halted recovery, source and flag isolation, and byte
  equality through the CLI.
- `docs/specs/FLEET-924.md` defines the input and expected output.

Verify with `go test -race -p 2 ./cmd/gelt-shadow-fleet/...` and
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
Record command outcomes against the frozen commit in the PR.
