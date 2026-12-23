---
ticket: FLEET-671
status: NOT_QUALIFIED
scope: retrospective offline Train+Val only
base: 5fca71cc3b5d27c0301c2f9a85a9dd05542d3e5d
tier3_locked: true
---

# Batch 9 preregistration

Freeze before scoring. No search or subsequent rule changes. Files are
this document and research/campaigns/{batch9_barbell_500_trainval,
test_batch9_barbell_500_trainval}.py. Reuse Batch 8 preflight, Batch 7
directory and venue pins. The macro manifest requires false for holdout
materialization. The two exact legacy airlocked crypto manifests omit
that field. Accept that omission only with those authenticated manifests
and exact Train+Val inventories, reject any materialized flag. Never
inspect any holdout location. Verify all hashes before decoding bars.

- Common UTC dates [2023-03-05, 2025-09-11). Start flat at $500 excluding
  owner BTC. Keep $50 inert. Independent ETF/crypto caps 225/225 (primary),
  270/180, 450/0 and 0/450. No replenishment or cross-funding.
- Preserve Batch 8 ungated 120-session rotation, every fifth ETF session
  from the first 2021 session. Pre-window ETF history for signals only.
  SPY excluded. Crypto waits 56 completed bars, then selects one of BTC
  and ETH by strongest strict 55-close breakout. Exit below prior 20
  closes, no same-day reversal. Prior closes only, lexical tie breaks.
- Next available instrument open, fractional units, inside-cap entry
  fees. ETF 5/5 and crypto 15/25 bp times 1, 2, 3. Minimum entries 100/150,
  deadbands 25/50 on new exposure. No same-name resizing. Full exits
  override bands, fail the run on any gross exit below $10. At least
  one session between entry and exit. Liquidate at last available open.
  Mark post-cost at opens, carry last ETF mark on closed days. UTC date
  alignment is descriptive, not simultaneous executable prices.
- Count transitions into equity <=425 and equity <=85% of running peak
  independently, including equality. Record every date. Audit only,
  continue the counterfactual path without enforcing a halt. Report worst
  peak loss over up to 30/60 calendar intervals, and overall drawdown.
- Pearson on adjacent daily simple returns and on running percentage
  drawdown levels, null for flat series. Compute exact signed moments,
  display correlations truncated toward zero to six decimals. Returns and
  losses in percent to six decimals, exact rational values in JSON.
  Compare Coinbase and Alpaca portfolio daily returns at each stress.
  Use Batch 8 concordance thresholds on each allocation with crypto
  (>=160 intervals, >=15 secondary crypto sides, >=80% active crypto
  position agreement excluding mutual cash, >=0.8 base portfolio return
  correlation, positive secondary portfolio daily means at all stresses).
  ETF-only venue comparison inapplicable.
- These retrospective results cannot transfer to the FLEET-669 repository
  candidates. Those are independent $10,000 high/low channel books with
  25 bp symmetric fees and 5 bp slip, no combined ETF executor. No host
  state inspected. No qualification, advice, activation or spend.

## Verification and evidence boundary

Rules frozen at `3a8e9f3e9dff70a48399b60ea85b8b204a31c4dd`.
One blind Luna max review passed on
`e273ff23627616014eeaa32a4f872cebe69a7c98`. All seven tests passed via
`python3 -m unittest research/campaigns/test_batch9_barbell_500_trainval.py`.
An additional socket-disabled synthetic check covered the full 921-date
shape with weekday ETF sessions, all 24 portfolio paths, and integer
moment identities against direct Fraction sums. These are synthetic checks.

The three permitted manifest headers matched the following SHA-256 pins.

| Prefix | Manifest |
| --- | --- |
| Macro | 165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf |
| Coinbase | 2402bc607d1d21e678111ba6affb6b005c08e500566831cb7e02db11b4eb84a9 |
| Alpaca | 0381a55af509f3976d4e2d0c58dfc00e2369294a8c800ce3eddd6ac3ad2bee84 |

The single empirical invocation under the shared lock ended with signal
15 (exit 143). No output or completion receipt survived. Scorer startup
and payload verification are unconfirmed. No repeat invocation, real
metrics, digest or qualification claim. Status remains NOT_QUALIFIED.

## Authorized recovery — NOT_QUALIFIED

The original exit 143 and empty output remain recorded above. No matching
prior process or open file user remained, and no prior score was observed.
One separately authorized recovery ran the unchanged scorer at
`5ed2a9d4d05f18bc09ef1087a9c0fd640b0c0fd4`. The preregistration, code
and synthetic tests did not change. No additional review or scoring pass.

- Command `python3 -m research.campaigns.batch9_barbell_500_trainval`
  with the socket-denying audit hook, shared lock and a 1,800-second limit.
- UTC on 2026-12-23, queued 06:29:24, started 06:32:52, ended 06:33:08,
  exit 0. Scorer SHA-256
  `88f799c1ab1220e7f3c6f23d61557895a55ed177fb7bf440604b3e6c0fee728c`.
- Aggregate JSON stdout (29,398 bytes including newline) SHA-256
  `3d0b0ea13f1c8a7774dda9be3d489fe5e7512c410b9bdb3a2efa922fbb7c5e53`.
  The pinned preflight completed. No holdout access or raw data in Git.

Both mixed allocations stayed above both audit thresholds at every cost
on these historical marks. Both standalone paths breached the peak rule
under stress. Breakers are descriptive, so returns include later activity
even after a trip. These are cumulative retrospective returns on $500
including reserve. They do not establish independent validation.

All figures use the 921 UTC dates from 2023-03-05 through 2025-09-10 inclusive. Percentages and Pearson coefficients truncate toward zero to six decimals. DD is a positive loss. Dates are episode entries, with — for zero and one date per trip. Every row had zero stranded exits.

| ETF/crypto USD | Venue | Cost × | Net % | DD % | 30d DD % | 60d DD % | Daily r | DD r | $425 trips | 15% trips |
|---|---|---:|---:|---:|---:|---:|---:|---:|---|---|
| 225/225 | coinbase | 1 | 102.878394 | 10.483677 | 10.483677 | 10.483677 | 0.037409 | 0.340290 | — | — |
| 225/225 | coinbase | 2 | 99.854304 | 10.592434 | 10.592434 | 10.592434 | 0.037239 | 0.342203 | — | — |
| 225/225 | coinbase | 3 | 96.839535 | 10.702610 | 10.702610 | 10.702610 | 0.037043 | 0.343970 | — | — |
| 225/225 | alpaca | 1 | 107.043205 | 10.487593 | 10.487593 | 10.487593 | 0.036362 | 0.321653 | — | — |
| 225/225 | alpaca | 2 | 104.182353 | 10.596408 | 10.596408 | 10.596408 | 0.036230 | 0.320383 | — | — |
| 225/225 | alpaca | 3 | 101.330334 | 10.706643 | 10.706643 | 10.706643 | 0.036074 | 0.318342 | — | — |
| 270/180 | coinbase | 1 | 98.270815 | 12.425760 | 12.425760 | 12.425760 | 0.037409 | 0.340290 | — | — |
| 270/180 | coinbase | 2 | 95.493754 | 12.547384 | 12.547384 | 12.547384 | 0.037239 | 0.342203 | — | — |
| 270/180 | coinbase | 3 | 92.724507 | 12.670495 | 12.670495 | 12.670495 | 0.037043 | 0.343970 | — | — |
| 270/180 | alpaca | 1 | 101.602664 | 12.429427 | 12.429427 | 12.429427 | 0.036362 | 0.321653 | — | — |
| 270/180 | alpaca | 2 | 98.956193 | 12.551101 | 12.551101 | 12.551101 | 0.036230 | 0.320383 | — | — |
| 270/180 | alpaca | 3 | 96.317147 | 12.674263 | 12.674263 | 12.674263 | 0.036074 | 0.318342 | — | — |
| 450/0 | coinbase | 1 | 79.840503 | 19.738981 | 19.738981 | 19.738981 | — | — | — | 4 · 2024-08-02, 2024-11-06, 2024-11-11, 2025-01-23 |
| 450/0 | coinbase | 2 | 78.051556 | 19.888761 | 19.888761 | 19.888761 | — | — | — | 6 · 2024-08-02, 2024-09-30, 2024-11-06, 2024-11-11, 2025-01-27, 2025-02-03 |
| 450/0 | coinbase | 3 | 76.264395 | 20.039981 | 20.039981 | 20.039981 | — | — | — | 6 · 2024-08-02, 2024-09-30, 2024-10-07, 2024-11-06, 2025-02-03, 2025-02-28 |
| 450/0 | alpaca | 1 | 79.840503 | 19.738981 | 19.738981 | 19.738981 | — | — | — | 4 · 2024-08-02, 2024-11-06, 2024-11-11, 2025-01-23 |
| 450/0 | alpaca | 2 | 78.051556 | 19.888761 | 19.888761 | 19.888761 | — | — | — | 6 · 2024-08-02, 2024-09-30, 2024-11-06, 2024-11-11, 2025-01-27, 2025-02-03 |
| 450/0 | alpaca | 3 | 76.264395 | 20.039981 | 20.039981 | 20.039981 | — | — | — | 6 · 2024-08-02, 2024-09-30, 2024-10-07, 2024-11-06, 2025-02-03, 2025-02-28 |
| 0/450 | coinbase | 1 | 125.916285 | 14.670923 | 11.307218 | 11.341961 | — | — | — | — |
| 0/450 | coinbase | 2 | 121.657052 | 15.366474 | 11.603157 | 11.843938 | — | — | — | 2 · 2024-10-10, 2025-06-21 |
| 0/450 | coinbase | 3 | 117.414676 | 16.226460 | 12.049240 | 12.360023 | — | — | — | 6 · 2024-10-02, 2024-10-10, 2024-10-18, 2024-10-22, 2024-10-26, 2025-06-21 |
| 0/450 | alpaca | 1 | 134.245907 | 14.669986 | 11.307908 | 11.307908 | — | — | — | — |
| 0/450 | alpaca | 2 | 130.313150 | 15.348129 | 11.365791 | 11.365791 | — | — | — | 1 · 2024-10-10 |
| 0/450 | alpaca | 3 | 126.396274 | 16.032895 | 11.557597 | 11.816577 | — | — | — | 5 · 2024-10-02, 2024-10-10, 2024-10-18, 2024-10-22, 2024-10-26 |

| ETF/crypto USD | Active matches | Alpaca crypto sides | Portfolio r 1× / 2× / 3× | Positive Alpaca means | Concordant |
|---|---:|---:|---|---|---|
| 0/450 | 395/410 | 18 | 0.995582 / 0.995477 / 0.995361 | True / True / True | True |
| 225/225 | 395/410 | 18 | 0.997094 / 0.997036 / 0.996971 | True / True / True | True |
| 270/180 | 395/410 | 18 | 0.997939 / 0.997898 / 0.997853 | True / True / True | True |
