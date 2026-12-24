---
ticket: FLEET-716
base: 181f7d1b159e834f6c056ad3d847f09f40cb9372
scope: loopback Cobalt read-only summary
tier3_locked: true
status: pending-owner-pixel-sign-off
---

# Qualification & Bench Status

The existing read-only Terminal Cobalt mux shows a compact comparison
of the frozen barbell and the three Train+Val bench summaries. It does
not decide qualification, recompute results or select a winning batch.
Explicit owner pixel sign-off in Dot is required before leaving draft.
This change grants no activation, deployment or trading authority.

## Operator contract

`NewCobaltConsole` captures `GELT_COBALT_BENCH_SUMMARY` once. No path
defaults, request overrides or discovery. Only point the setting at a
dedicated aggregate export. The reader accepts an absolute clean path
to an effective-user-owned, single-link 0600 regular file of at most
65,536 bytes. It rejects directory and leaf symlinks, checks file
identity and change time around the bounded read, and never serves
the file or reports its name, location or error details.

The optional v1 envelope below is a **synthetic example**. Metrics are
percentage points supplied as quoted base-10 decimals or integer ratios.
Net cannot be below −100 and maximum drawdown must be in [0, 100].
Values are checked before rounding to two places for the wire. All
fields are required. The only alternative evidence tag is `published`,
for an operator-supplied historical aggregate. The tag describes the
source's assertion. The strip labels these metrics “Operator supplied ·
unverified” because Cobalt cannot authenticate the underlying experiment.

```json
{
  "schema": "gelt.cobalt.bench.v1",
  "evidence": "synthetic",
  "status": "NOT_QUALIFIED",
  "tier3_locked": true,
  "route": "ROUTE_SHADOW_ONLY",
  "owner_btc_floor": "0.000207247",
  "lead_id": "f8dc7ebc",
  "holdout_result": "FAIL",
  "bench_scope": "Train+Val only",
  "bench": "volcap + lowvol",
  "results": {
    "lead":    {"net_pct": "-50/3", "max_dd_pct": "19.25"},
    "batch17": {"net_pct": "35.75", "max_dd_pct": "20/3"},
    "batch18": {"net_pct": "0",     "max_dd_pct": "7.21"},
    "batch20": {"net_pct": "42.10", "max_dd_pct": "8.52"}
  }
}
```

The historical lead and the bench use separate labels and evidence
windows. The shared NOT_QUALIFIED status applies to all four rows.
Missing, malformed, ambiguous or unsafe input removes the entire
comparison. The dashed UNAVAILABLE state retains the route and locks.
The owner's BTC floor is separate inventory, never added to portfolio
metrics. A zero result is distinct from a missing result.

## Files

- `pkg/server/cobalt_v2.go` wires startup, state and event refreshes.
- `pkg/server/cobalt_v2_bench.go` reads and validates the selected export.
- `pkg/server/cobalt.html` renders the strip and keeps Indicative ≠ OPRA
  together on one line.
- `pkg/server/cobalt_v2_test.go` exercises the file, mux and wire contract.
- `pkg/server/testdata/cobalt_v2.cjs` captures both states from the local
  binary and tests updates over events and polling.
- `docs/specs/FLEET-716.md` records the contract and evidence.

## Verification and completion

The focused Linux race run passed with Go 1.26.8. The standalone binary
was built from this checkout. The repository-pinned Playwright runner
used sandboxed Chrome on loopback and disposable synthetic inputs.

```sh
go test -race -p 2 ./pkg/server/... ./test/archcheck/...
go build -p 2 -o "$proof/cobalt" pkg/server/cobalt_v2_cmd.go
node pkg/server/testdata/cobalt_v2.cjs "$proof/cobalt" "$proof"
```

The populated and unavailable 1366×768 and 390×844 PNGs were inspected
locally. Both cards fit in the viewport. The indicative label stayed on
one line. The fixture's −50/3 and 20/3 rendered as −16.67% and 6.67%.
The strip had no controls or links. A 0644 replacement mode removed all
results and 0600 restored them via desktop events and mobile polling.
The runner also checks the published tag with the same invented metrics
and requires the unverified source label before restoring the fixture.
Only GET /, /api/state and /events were observed. No page or console
errors or warnings. The existing portfolio preview remains synthetic.
No running console, real reports, credentials, market data or sealed
inputs were used. Pixel approval remains an explicit owner gate.
