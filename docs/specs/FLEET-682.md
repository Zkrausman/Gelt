---
ticket: FLEET-682
status: DRAFT
scope: offline qualification runner
evidence: synthetic only
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Locked $500 barbell qualification

This change provides the calculation and receipt for a separately authorized
single shot. It grants no permission to inspect data, run the actual evaluation,
activate a strategy or place orders. The runner has no service client, tuning
flags or data discovery. A new destination is required for every receipt.
The owner controls the single-shot procedure outside this command.

## Input contract

`gelt-shadow-fleet -op qualify-barbell500-holdout -manifest <path> -etf-tape <path> -crypto-tape <path> -out <path>`

Supply each flag exactly once. Use absolute clean JSON paths under private
0700 directories outside repositories and restricted trees. The operator
uses the existing rooted, no-symlink checks and requires single-link, owned
0600 regular inputs. The staged manifest must be a byte-identical private
copy of [the frozen candidate](../../cmd/gelt-shadow-fleet/manifests/candidates/qualification/barbell500-225-225.json)
with SHA-256 `f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`.
Check its 64 KiB limit, digest, schema, candidate, one-session hold and
route locks before opening tapes. Each tape and the output have a 1 MiB limit.

Each tape supplies `tier3_locked`, `route`, `source`, ascending UTC midnight
Unix seconds in `sessions` and an aligned `bars` map of positive decimal string
pairs `[open,close]`. Validate each caller-supplied source independently against
`synthetic`, `coinbase` and `alpaca`. An ETF and crypto venue can differ.
The receipt reports the crypto label and binds both tapes by digest.
The labels alone establish no provenance. Existing replay retains its
own source convention.

* GLD, QQQ, SMH, SPY, TLT and XLE require 2020 history, an explicit first
  2021 session, at least 121 sessions before 2025-09-11 and an open in each
  window. Require coverage through 2026-12-01 or 100 sessions from July 1.
* BTC/USD and ETH/USD require unbroken daily opens starting at least 56 days
  before 2025-09-11, covering the final ETF session and including at least
  150 days from 2026-07-01. The last ETF session is therefore the last
  common day. Ignore later crypto bars in the calculation.

## Window accounting and decision

`RETROSPECTIVE_OVERLAP` spans [2025-09-11, 2026-07-01) UTC. Batch 7/8
overlap makes this diagnostic only. `STRICT_UNSEEN_HOLDOUT` starts on July 1
and includes the last common day. Its `independent_oos` flag records the
owner-selected temporal split. Synthetic tests cannot establish independent
provenance or prior non-use of any observations.

Start each window and cost tier with two flat $225 books, $50 inert cash
and a $500 high-water mark. Keep prior closes and the first 2021 ETF
session index for 120-session momentum on every fifth session. SPY remains
excluded. Use the existing 55/20 crypto breakout, $100/$150 entry floors,
$25/$50 deadbands, one-session minimum and 5/5 and 15/25 bps entry/exit
costs scaled by 1×, 2× and 3×. Apply [permanent enforcement](FLEET-680.md)
at equity ≤ $425 or drawdown ≥ 15%. Each open position exits at its next
available open after a trip. Each book liquidates at its own final open
within the window. Reject stranded dust and unreconciled or nonflat results.

The `gelt.barbell500.holdout_qualification.v1` receipt binds all three input
byte digests. Timestamps are UTC RFC 3339. Sides, switches and fees list ETF
then crypto. Net return is final equity divided by 500 less one. Drawdown
is a positive loss fraction. Exact recurring values retain the money package's
rational strings. Only the second window decides the gates. Require positive
2× net and zero trips, drawdown strictly below 15% and zero dust at every
tier. A failed gate is a valid result. Publication uses 0600 and atomic
`RENAME_NOREPLACE`. Stdout contains only the JSON SHA-256 of the receipt
and a newline.

## Implementation and synthetic evidence

* `internal/barbell500/qualification.go` validates calendars and evaluates
  separate books. `replay.go` shares row parsing and gives each sleeve a final
  open, preserving the original replay cutoff by default.
* Under `cmd/gelt-shadow-fleet/`, `operator.go` isolates the operation,
  `barbell500.go` shares byte decoding and `barbell500_holdout.go` checks
  the pin, binds inputs and publishes the receipt.
* `internal/barbell500/qualification_test.go` covers calendar bounds, entry
  fees from fresh capital, prior signals, rotation phase, separate terminal
  opens, breaker isolation and exact gate boundaries.
* `cmd/gelt-shadow-fleet/barbell500_holdout_test.go` builds the command and
  uses invented tapes under a private temporary directory. One changed
  manifest byte, extra flags, unsafe files and overwrite attempts fail.
  The July 10 Friday breach exits BTC on July 11 and GLD on July 13 with
  two sides per book, no re-entry and zero dust. The receipt hashes to
  `fb1bb111bad4b7c31363ad5c881177507e8ebfdc961a1fc504ef2ab532057eaf`.
  Changing all bars from July 1 leaves the earlier window byte-identical.
  The second receipt hashes to
  `31d74b7bb1b1ad0b2ae80322269196a5321bcb3e4f26f9faf442a4f5e3c771f0`.

The frozen Python synthetic parity test reported 0.000000 equity drift at
all three stresses. TestArchitecture reported zero inversions, unclassified
packages or new islands, with the existing Rule L finding unchanged.
Local validation uses Linux Go 1.26.12. See the draft PR for the reviewed
commit, full race results and hosted checks. Real evaluation remains sealed.
