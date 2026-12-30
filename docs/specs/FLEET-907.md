---
ticket: FLEET-907
issue: 814
base: 91bb9aa77e0271808ea1b698c23b3e592da55c8c
tier: 1
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
holdout_accessed: false
---

# Four-pillar fault recovery

## Scope

- `test/shadow_e2e/four_pillar_fault_recovery_e2e_test.go` adds the Linux
  test `TestFourPillarFaultRecovery`.
- `docs/specs/FLEET-907.md` records its inputs, faults and assertions.

Each scenario generates 21 daily candles per product for June 10–30, 2025
UTC. The collector uses an in-memory HTTP transport and virtual timers
inside `testing/synctest`. Lifecycle decisions use explicit UTC timestamps.
The outer monotonic clock measures all three scenarios together and must
stay strictly below five seconds. There are no wall-clock sleeps, historical
observations, network connections, credentials, orders or production edits.

## Injected faults and expected results

| Fault | Assertion |
| --- | --- |
| Collection at close minus 600 seconds | Reject the incomplete interval before any request reaches the transport. |
| BTC succeeds, then ETH returns 429 or 500 | For each status, exhaust four ETH attempts at virtual offsets 0, 5, 10 and 15 seconds. Return the matching status and no partial frames. Accept the next complete six-product collection. |
| Final buy cut halfway through its JSONL record, with a torn temporary snapshot | Reopen twice. The journal, snapshot, source and export must be byte-identical to the uninterrupted run, including just one final buy. |
| One changed hex digit in a newline-terminated state hash | Halt at the preceding bar and preserve every byte of the damaged journal. |
| Decision clock 600 seconds ahead of the daily age limit | Freeze promotion in shadow with no allocation. At the limit itself the healthy control must qualify. |
| Decision clock regresses 600 seconds after qualification | Reject the write and preserve the receipt journal, binding and snapshot. |
| Crash after syncing the demotion receipt but before publishing the new binding and snapshot | Refuse preview. Reopen the earlier checkpoint with the complete journal twice. Recover the same snapshot and full exit plan with no extra receipt. |
| Crash after only the BTC leg of the exit | Reopen an independent copy of the committed checkpoint with the saved post-BTC inventory. Two replays must reuse the demotion key and flatten only 1.25 GLD, with zero additional BTC. |

The crash fixtures reconstruct persisted bytes at each interruption. They
exercise the replay and routing APIs without killing a process or submitting
an order. The daily BTC rule runs under the `lowvol-capped-core` routing ID.
The shadow book supplies the digest, clock, fill count, drawdown and BTC
quantity. GLD inventory, qualification statistics and detector observations
are synthetic inputs to the lifecycle and router.

## Demotion and conservation

After 20 bars and 16 alternating fills, the healthy replay advances from
`shadow_active` to `paper_allocated` at weight 0.45. The recovered final buy
precedes the next decision. No scenario requests a target stage.

| Independent input | Expected receipt and exit |
| --- | --- |
| Four losses of 2.8 standard deviations followed by a loss of 4.6 | Slow loss reaches 14.05 while fast loss stays at 8.3. Lifecycle records `ALPHA_DECAY` and the router reports `CUSUM`. |
| Final mark of 70 instead of 120 | The shadow book exceeds 25% drawdown and triggers `DRAWDOWN_BREACH`. |
| Realized slippage of 16 bps against 5 bps modeled | Drift of 11 bps exceeds the 10 bps limit and triggers `SLIPPAGE_DRIFT`. |

Each breach must write exactly one demotion, clear allocations and restore
the full cash weight. The locked shadow-only plan must halt entries, set
weight to zero and return `FLATTEN_TO_ZERO` under that receipt key. The
full exit removes 95.022822186 synthetic BTC and 1.25 GLD, leaving exactly
0.000207247 BTC. An inventory short by 0.000000001 BTC must yield no plan.

## Verification

An independent rational-arithmetic check of the lagged breakouts, fees,
slippage and quantity rounding yielded 17 fills and 95.022822186 BTC.
Maximum drawdown was approximately 15.508% for the control and 41.033%
for the lower final mark. These are fixture calculations. The focused race
test supplies the runtime evidence.

```sh
go test -race -run TestFourPillarFaultRecovery ./test/shadow_e2e
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
