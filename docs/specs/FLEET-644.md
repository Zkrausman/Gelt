---
ticket: FLEET-644
base: 90ed484acb9b686429cc94b00cc93f71de510af9
scope: offline sealed qualification and dossier replay
native_evidence: NOT_PROVED
activation: false
---

# Frozen factory qualification

The existing four-argument CLI accepts the factory's raw, closed rule packet
and a separate `SealedPlan`. V5 accepts only `1h` with zero carry. V5.1
accepts `1d` and `1h`, including six-way momentum rotation and both
single-asset reversions. BTC, ETH, SOL, AVAX, LTC and LINK use USD pairs.
V1 keeps its existing envelope, plan, tape, receipt and dossier.

## Trust boundary

- An independent custodian must supply the committed plan digest and verify
  preregistration, screen eligibility, actual availability records and unused
  holdout status. Never backdate a plan or reuse previously scored windows.
  Neither an argument hash nor a timestamp proves the custodian's history.
  The published retrospective screens do not supply this evidence.
- The repository build has **no release**. It returns `NOT_PROVED` before
  reading the tape even if all caller-provided hashes agree. A controlled
  custodian build pins `gelt/pkg/backtest.sealedReleaseSHA256` at link time
  to the approved plan file digest. This commitment covers the family,
  selection, thresholds and exact tape including KnownAt. The custodian
  must attest eligibility and exclusive use before issuing that build.
  There is no runtime flag for supplying this trust anchor.
- For verification only, the custodian also pins
  `gelt/pkg/backtest.sealedReceiptSHA256` to the original CLI receipt bytes
  including the terminal LF. Pure Qualify and v2 dossiers require both
  commitments. A replay build returns no scores on receipt mismatch.
  Trust depends on the integrity and custody of the binary and ledger.
- `gelt.sealed.v1` freezes the exact tape SHA-256, selected canonical
  ConfigSHA256, ordered family, source, split, UTC FrozenAt before the first
  scored open, initial USD cash, minimum scored bars, minimum net return and
  maximum close drawdown in bps. See the empty-input contract in
  [edge_test.go](../../cmd/gelt-qualify/edge_test.go). It is a refusal test.
- Use factory compact sorted JSON plus LF for packet, family and holdout
  identities. Candidates and Missing are individually sorted digest lists,
  concatenated in that order with 3–8 unique members. The selected packet
  must be in Candidates. HoldoutSHA256 covers the factory sealed object
  with source_sha256, timeframe, end and holdout_end in Unix seconds.
- The only trusted object identities are the twelve FLEET-635 Coinbase
  Exchange hashes from the published snapshot. The catalog digest is
  `84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761`.
  The factory split uses whole UTC days. Daily history begins 2021-09-30,
  scoring [2025-12-05, 2026-12-22). Hourly history begins 2023-03-05,
  scoring [2025-04-15, 2025-10-25). The allowlist authenticates bytes.
  It confers no permission to score either interval.
- Tape JSON (32 MiB maximum) requires SourceSHA256, Origin `native`,
  Synthetic false, Objects and KnownAt. Both maps have exactly the packet
  symbols. Embed each original lake object array verbatim without its final LF,
  which is restored for hashing. KnownAt supplies one independently evidenced
  UTC timestamp per row, exactly at bar end. Missing, delayed, off-grid,
  duplicate or malformed observations invalidate the entire attempt.
  No interpolation or inferred availability.
- CLI usage remains `gelt-qualify packet.json plan.json PLAN_SHA256 TAPE_SHA256 < sealed-tape.json`.
  For an authorized first attempt, before reading stdin it exclusively creates and
  syncs `consumed-HOLDOUT_SHA256` in the working directory with the plan
  digest. Even interruption or invalid input consumes this local attempt.
  Preserve a single protected working directory. This cannot prevent copying
  data or replacing a directory. There is no global ledger.

## Replay and evidence

The book starts in cash. V5 warms votes and ATR through the prefix. V5.1
warms the exact finite indicator history ending one bar before the scored
open. Each decision uses completed candles only. The strategy and passive
equal-weight buy-and-hold control pay 25 bps one way on BTC/ETH and 50 on
each alt, charged on absolute changes from drifted weights and on terminal
liquidation. Cash returns zero. All three scenarios (1×, 2×, 3×) must meet
the frozen strategy limits. Zero strategy sides leave the result unproved.
Price lexemes and turnover use exact rationals. At each next open and final
close the account rounds down to 10^-8 USD. Close marks use the same scale.
Receipts expose aligned target weights, tier costs, sides, net units and
drawdown numerator and denominator for each scenario.

The `gelt.dossier.v2` manifest retains authorized_local origin, requires
COINBASE_EXCHANGE and strategy ID `factory-` plus the first 32 config hex
digits. Pin packet, plan, sealed-tape, qualification, replay and decay JSON
files. Both complete receipts must match the trusted digest and recomputation, including stressed
paths. The existing independent forward decay gate still applies.
No deployment, promotion, service interaction or trading authority.

## Files and checks

- `pkg/backtest/qualification.go`, `sealed.go` and `sealed_replay.go` implement
  dispatch, admission, target generation and exact accounting.
- `pkg/backtest/dossier.go` checks identity and recomputes pinned evidence.
- `cmd/gelt-qualify/main.go` reserves the CLI attempt.
- `pkg/backtest/sealed_test.go` and `cmd/gelt-qualify/edge_test.go` exercise
  mechanics on invented inputs, published metadata identities, refusals,
  causality, stress, receipt drift and local repeat attempts.

Run the ticket race packages and verbose TestArchitecture under the repository
heavy-test lock. Match TMPDIR to GOTMPDIR for subprocess fixtures. See the
PR for exact verification receipts. No original candles, sealed rows or real
forward records were used. There is no empirical qualification result.
