---
ticket: FLEET-812
issue: 638
risk: routine
tier: offline
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Compiled capped-core Paper rehearsal

## Scope

- `test/shadow_e2e/manifest_qualify_e2e_test.go` joins the direct controls before starting either CLI phase. The deadline starts after setup, compilation and the worker join. One five-second budget (fifteen under race detection) covers all seven successful executions and three refusals, including publication checks. A final ordinary check includes the parity comparisons in the same five seconds. The test logs total wall time separately.
- `test/shadow_e2e/capped_core_paper_rehearsal_test.go` runs compiled fleet and Paper entry points against invented July 2–3, 2025 fixtures. A single strict five-second deadline covers fixture creation through the last Python audit in both modes, excluding Go compilation.
- `docs/specs/FLEET-812.md` records the coverage and local evidence.

## Coverage matrix

| Stage | Evidence checked |
| --- | --- |
| Forward publication | The compiled fleet driver calls the real main with a fixed clock and rejects HTTP. Both active inverse-volatility capped-core receipts match their input hashes, private files, shadow route, Tier 3 lock, $225 ETF ceiling and $50 reserve. |
| Entry | One second before the NYSE open GLD defers. At the open a wide GLD spread vetoes only that sleeve. Tight quotes produce day and GTC limit claims at the asks. Scripted successful order lookups reproduce the preview and sleeve copies. |
| Settlement | A full GLD fill and an already canceled $10 BTC partial fill reconcile together. The 25 bps base fee leaves 0.000099750 strategy BTC in addition to 0.000207247 protected BTC. |
| Close and restart | At $425.00 the ETF session is closed and $7.98 of BTC is below the order minimum. The 0600 trigger and digest survive a process restart and a new active receipt. The prior cycle and fill ledger remain unchanged at the breach. |
| Rebound | GLD stays fixed while the synthetic BTC mark raises equity to $460.00. Identical inputs show positive targets in the stateless control and only priority market exits in the latched journal. Independent client IDs bind both GETs. |
| Flat confirmation | A snapshot one BTC wire tick short leaves the latch and fills intact. Terminal lookups with $459.8928293 net cash and exactly the owner floor clear the latch without reentry. Four fills remain across both cycles. |
| Operational audit | The compiled drift audit checks both pairs of fills. The production Python preflight and healthcheck accept both settled packets and reject a wide spread, torn sleeve, active latch and insufficient BTC inventory. |

The health fixture copies only the original per-cycle order and sleeve claim bytes
expected by the operator. It binds the opening snapshot, receipt, optional quotes
and drift by SHA-256. The test verifies the strategy and bar before projecting the
drift rows to the operator's order-key schema. Publication time comes from the
confirmed cycle. An unresolved breaker is rejected before drift processing.
The synthetic approval window and empty environment stub exist only in private
temporary state. No credentials, historical feeds, network, POST, DELETE, sleep,
host services or activation are involved.

## Local verification

Go 1.26.12 on Linux, two logical processors per Go process and package
parallelism two. The focused runs on `62c444e7` used fresh test executions.
Rehearsal timings exclude Go builds. Manifest totals include the build, setup,
all direct controls, compiled executions and final comparisons.

| Mode | Rehearsal | Manifest CLI | Manifest total |
| --- | ---: | ---: | ---: |
| Ordinary | 835.229444 ms | 4.602356059 s | 6.466938743 s |
| Race | 1.260897421 s | 4.31572628 s | 13.139860619 s |

Both runs passed seven distinct replays, 21 exact tier comparisons and three
exit-2 refusals. The ordinary run also passed the final five-second check
through the last comparison.

Before the timing correction, the outer deadline interrupted replay 4 on
the same base after 5.01 s, including about 2.36 s of direct controls.
That earlier run never reached the refusal checks. The corrected test uses
the test context for setup and starts the timeout only after the worker exits.
