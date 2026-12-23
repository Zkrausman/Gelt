---
ticket: FLEET-677
status: DRAFT
scope: offline synthetic and cutoff-safe Train+Val replay
base: 1cdd5c8aa96583212c181e711ae73160cf72ad77
tier3_locked: true
route: ROUTE_SHADOW_ONLY
min_hold_sessions: 1
---

# Combined $500 shadow replay

The only strategy is the 225/225 allocation from [Batch 9](FLEET-671.md).
Start flat on 2023-03-05 UTC. Keep $50 inert throughout the 921 calendar
days ending 2025-09-10. The books never share capital or use owner BTC.
There is no execution, network, activation or holdout path.

## Operator

Run the compiled `gelt-shadow-fleet -op replay-barbell500 -etf-tape /private/etf.json -crypto-tape /private/spot.json -out /private/report.json`.
Use clean absolute paths outside repositories and the data lake, in owned
0700 directories. Each input must be an owned single-link regular 0600
file of at most 1 MiB. Symlinks and existing destinations fail. A successful
run atomically publishes a new 0600 JSON file and prints its SHA-256.

Both JSON objects have exactly five fields. Set `tier3_locked` to true and
`route` to `ROUTE_SHADOW_ONLY`. The `source` pair is macro with coinbase or
alpaca, or synthetic with synthetic. The `sessions` array contains UTC
midnight Unix seconds. The `bars` object maps each symbol to one
[open, close] string pair per session, with positive decimal prices of up
to 18 integer and 18 fractional digits. Use the pinned 1,288-session
Macro-6 calendar for ETF history and the exact 921 days for both crypto
series. Synthetic ETF fixtures use every weekday from 2021-01-04.
Source labels alone cannot attest to data provenance. The test adapter
authenticates the private caches before projecting them into these tapes.

## Locked model

- Every fifth ETF session from the first 2021 session, rank GLD, QQQ,
  SMH, TLT and XLE by prior close divided by the close 120 sessions earlier.
  Exclude SPY. Require a ratio above one. Carry marks over closures.
- After 56 daily observations, select BTC/USD or ETH/USD by strict
  breakout above the preceding 55 closes. Exit below the preceding 20
  closes. Break ties lexically. No crypto reversal on the exit date.
- Fill at the next open. Use fractional units with entry fees inside the
  lesser of cash and $225. Apply $100/$150 minima and strict $25/$50
  entry bands. Never resize the same name. Require at least one instrument
  session to exit and reject any gross exit below $10. Sell at the last
  open. Stress ETF 5/5 and crypto 15/25 bp at 1×, 2× and 3×.
- Check exact cash and fee conservation. Count entries into equity at or
  below $425 and loss of at least 15% from peak separately, inclusive.
  As in Batch 9, audit crossings and continue the counterfactual replay.
  This cannot release a trading halt. Return exact final dollars, peak loss
  fraction, ETF/crypto sides, position changes, fees, trip dates and dust.
  A rotation is two sides and one switch. Flat transitions count.

## Files and evidence

- `internal/barbell500/{replay.go,parity_test.go}` implement and test the
  exact Decimal ledger and frozen synthetic fractions.
- `cmd/gelt-shadow-fleet/{operator.go,barbell500.go,barbell500_test.go}`
  dispatch the isolated operation and test private publication and refusal.
- `test/archcheck/graph_test.go` classifies the reachable package at layer 2.
- `research/campaigns/test_barbell500_go_parity.py` builds the command and
  compares two byte-identical replays to the unchanged Batch 9 sleeve and
  audit functions. Its synthetic tests run without data. An absent local
  lake skips real parity and cannot establish a pass.
- `docs/specs/FLEET-677.md` records the contract and verification.

Only the three directories below are mounted read-only for the parity
receipt. All canonical manifest pins, exact inventories, private modes,
UTC bounds and false holdout flags are checked before reading bars.
Verify every payload hash before decoding, then check provenance, positive
finite OHLC and the complete common calendar. Never call Batch 9 inputs.
Frozen scorer SHA-256 is `88f799c1ab1220e7f3c6f23d61557895a55ed177fb7bf440604b3e6c0fee728c`.

| Directory | Manifest SHA-256 |
| --- | --- |
| trainval-macro-etf-6-1d | 165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf |
| trainval-coinbase-1d-pre20250911 | ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733 |
| trainval-alpaca-1d-pre20250911 | af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07 |

| Venue | BTC/USD SHA-256 | ETH/USD SHA-256 |
| --- | --- | --- |
| Coinbase | 57ccef409a64235891e052459dbe2a8d82ab263555d9671b78d44fb3ff7f7a6a | f3dd92cc859d4008c97677435c5578faeeaef6055b48781a026c225797e3992a |
| Alpaca | 95eae46296d94f13b502e3a7f0683f721620631582bba431aae44c74f5b8f9d8 | b75d587e3216ae5d890131bff4b8322424271389efb9c21df13a65748407e085 |

## Linux verification

Go 1.26.12, build VCS stamping disabled, two workers, disk Go scratch,
serialized under the shared lock with external networking disabled.
`go test -race ./internal/barbell500/... ./cmd/gelt-shadow-fleet/... ./test/archcheck/...`
passed. Architecture reached 48/57 packages with no inversions, unclassified
packages or new islands. Nine existing islands and the recorded Rule L
finding in cmd/gelt-btc-paper remain unchanged.

`python3 -m unittest research/campaigns/test_barbell500_go_parity.py`
passed all three tests with no skips. The four crypto series each had
921 dates, no gaps and no bar at or beyond the cutoff. Exact rational
equality was required for equity, drawdown and both fees before truncating
for display. Both implementations produced the counts shown below.
Sides and switches read ETF/crypto. Trip dates matched exactly.

| Input | Cost | Go USD | Python USD | Drift | Go DD % | Python DD % | Sides | Switches | Floor/peak trips | Dust |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- | --- | ---: |
| synthetic | 1× | 508.310213 | 508.310213 | 0.000000 | 22.511244 | 22.511244 | 4/4 | 3/4 | 1/1 | 0 |
| synthetic | 2× | 506.226176 | 506.226176 | 0.000000 | 22.522477 | 22.522477 | 4/4 | 3/4 | 1/1 | 0 |
| synthetic | 3× | 504.154059 | 504.154059 | 0.000000 | 22.533699 | 22.533699 | 4/4 | 3/4 | 1/1 | 0 |
| coinbase | 1× | 1014.391970 | 1014.391970 | 0.000000 | 10.483677 | 10.483677 | 38/20 | 20/20 | 0/0 | 0 |
| coinbase | 2× | 999.271522 | 999.271522 | 0.000000 | 10.592434 | 10.592434 | 38/20 | 20/20 | 0/0 | 0 |
| coinbase | 3× | 984.197679 | 984.197679 | 0.000000 | 10.702610 | 10.702610 | 38/20 | 20/20 | 0/0 | 0 |
| alpaca | 1× | 1035.216026 | 1035.216026 | 0.000000 | 10.487593 | 10.487593 | 38/18 | 20/18 | 0/0 | 0 |
| alpaca | 2× | 1020.911766 | 1020.911766 | 0.000000 | 10.596408 | 10.596408 | 38/18 | 20/18 | 0/0 | 0 |
| alpaca | 3× | 1006.651674 | 1006.651674 | 0.000000 | 10.706643 | 10.706643 | 38/18 | 20/18 | 0/0 | 0 |

An earlier exploratory comparison used bounded in-window reads from
longer crypto files before the source restriction was clarified. Its
results were excluded. The table uses only the independently pinned
cutoff-safe files and synthetic inputs. No sealed location was accessed.
This is retrospective parity only. Holdout, activation and merge each
remain subject to explicit owner authorization.
