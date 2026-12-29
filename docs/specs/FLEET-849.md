---
ticket: FLEET-849
issue: 709
base: d58dff9250b4263514c7fdcc3f0bf6a1814ea110
scope: Tier 1 synthetic lifecycle and router sequence audit
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
files:
  - internal/router/sequence_oracle.go
  - internal/router/sequence_fuzz_test.go
  - cmd/gelt-lifecycle/main.go
  - cmd/gelt-lifecycle/sequence_audit.go
  - cmd/gelt-lifecycle/sequence_audit_test.go
  - docs/specs/FLEET-849.md
---

# Synthetic lifecycle and router audit

Run `gelt-lifecycle -sequence-audit --seed 849 --count 1000`. The standalone
mode accepts either flag spelling with one or two dashes. Seed and count
are unsigned base-ten integers. Defaults are 849 and 1000. Count ranges
from 1 through 10000. Duplicate flags, positional arguments, other modes
and ranges that wrap uint64 fail. A failed check returns the first failing
seed and error without a success summary. Replay with that seed and
`--count 1`. All inputs are invented in memory. There are no credentials,
account reads, network requests, persisted checkpoints or trading grants.

## What a seed exercises

Seed S starts Go rand/v2 PCG(S, 849). The next sequence starts at S+1.
The two existing router representations require separate books. Both
receive the first shock. The multi-asset book checks the gate and exits.
The single-asset book checks settled capital and the account breaker.

- Draw two independent detector codes from `cfds`. Each represents a
  lifecycle.Preview window with synthetic returns or costs. Ten daily
  returns of -0.0175 trip slow ALPHA_DECAY (CUSUM). Five returns of
  0.037 trip FAST_BREAK. Drawdown 0.25000000000000000001 and realized
  slippage 15.00000000000000000001 against 5 trip DRAWDOWN_BREACH and
  SLIPPAGE_DRIFT. All arithmetic uses money.Decimal.
- The core tape is `h B hxhh B (hh | hxhh | xhh)`, where B is a draw,
  h offers a healthy generic paper candidate and x is a stale feed.
  Draw the suffix uniformly, then a BTC quantity of 1 to 9000000
  billionths and pair it with one TLT unit. The last observation probes
  drift just below 10 bps using the same numeric offset as the BTC draw.
- Retimestamp the independent observation receipts to consecutive UTC
  days with synthetic keys. Feed each prefix into CappedCoreReentry
  and each decision into routeCappedCore. This probes the stricter
  gate even when a generic candidate arrives early. It does not test
  journal persistence or claim a continuous historical decay prefix.
  Require FLATTEN_TO_ZERO on the triggering bar, both legs empty,
  exact owner inventory, zero weight and halted shadow routing. The
  second shock tests a fresh exit on an already flat book. Staleness
  resets the two-day streak. PAPER_ELIGIBLE never grants entry.
- Permute three BTC sleeves to select the first exit, waiting sleeve
  and survivor. Concentrated must rank 120 above 119.999999999999999999.
  PaperBook.Advance receives six synthetic closes with immediate
  terminal fee-free fills. At 90000 USD/BTC two $225 blocks open,
  one exits and the replacement enters only on the following bar.
  The next mark is 75000.000000000001. The last random bit selects
  75000 or 74999.999999999999. Both latch the $425 breaker. Returning
  to 90000 cannot reopen either sleeve.
- Check exact marks, proceeds, inventory and individual units, at most
  two funded sleeves, $50 reserve and 0.000207247 owner BTC outside
  equity. Reject any live stage or allocation. The options refusal
  changes at $2500 to the unconditional Tier 3 lock.
- Within a run identical intermediate gate prefixes and identical
  six-bar capital paths share verified results. Each seed routes a
  private ledger and replays its complete final gate history. Counts
  include shared bars. No cache or mutable book survives the invocation.

## Evidence

Default synthetic JSON summary

```json
{"schema":"gelt.synthetic.sequence.v1","seed":849,"count":1000,"core_bars":9999,"capital_bars":6000,"flatten_to_zero":2000,"recoveries":2000,"stale_bars":1655,"rotations":1000,"breaker_trips":1000,"max_funded_sleeves":2,"reserve_usd":"50.00","owner_btc_floor":"0.000207247","options_live_unlock_usd":"2500.00","live_allocated":"0.00","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","qualification":"NOT_QUALIFIED","violations":0}
```

On Linux with Go 1.26.12, GOMAXPROCS=2 and -p 2, the focused
`TestSequenceAuditThousand` took 1.63 seconds under the race detector.
The focused router package including the other sequence tests and
race runtime shutdown took 2.771 seconds. The three-second target
covers the seeded suite. The complete router, CLI and archcheck
packages also passed ordinary and race testing (5.349, 7.957 and
6.294 seconds respectively under race). A separate three-second
`FuzzSequenceAudit` campaign completed 601 executions without failure.
The new-findings lint gate reported zero issues.

The compiled CLI in an empty environment with only PATH, HOME and
GOMAXPROCS set produced byte-identical default, explicit and documented
JSON. Linux strace with network tracing across all threads recorded no
network system calls. Count zero exited 1.

### Timing correction after review

Hosted run 52602367373 passed all checks but logged 3.18 seconds for
the seeded test, exceeding the target. The correction reuses immutable
prefix receipts and identical BTC transitions within an invocation.
The transition key includes prior sleeves, latch, inventory, day, mark
and applicable rank and shock inputs. A regression compares every close
in eight shared paths against fresh books. The seed grammar, final full
history replays and safety assertions are unchanged.
The corrected focused race run took 1.23 seconds for the 1,000 seeds
and 2.475 seconds for the router package including the new regression.
