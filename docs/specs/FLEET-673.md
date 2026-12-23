---
ticket: FLEET-673
tier: 1
status: offline-verification
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Offline Macro-6 forward ledger

## Scope and files

- `cmd/gelt-shadow-fleet/operator.go` dispatches the offline operation before
  collector or legacy flag handling.
- `cmd/gelt-shadow-fleet/etf_simulate.go` loads one private input, invokes
  `etfshadow.Simulate` and publishes the six current summaries.
- `cmd/gelt-shadow-fleet/etf_simulate_test.go` covers synthetic replay,
  validation, atomic replacement and offline isolation.
- `docs/specs/FLEET-673.md` records the interface and evidence.

## Contract

`gelt-shadow-fleet -op simulate-etf-shadow -tape /private/in/tape.json -out /private/out/etf.forward.json`

An existing private output directory is also accepted. The ledger always
has the name `etf.forward.json`. Stdout contains only its SHA-256 receipt.
Use distinct collector and ledger directories to preserve the collector's
digest-only inventory. No feed, credentials, network, broker, activation,
Paper or real order path is required. The 0.000207247 BTC reserve stays
untouched. The two cap scenarios are independent simulations.

Accept a bare FLEET-670 tape or a daily adjusted IEX collector snapshot.
Check a digest filename against the input bytes. Reject duplicate names,
case aliases, invalid prices, unsupported provenance, non-shadow routes and
unlocked tapes. Ignore cached book contents and recompute from bars.
The simulator validates NYSE session completeness and rejects future input.
Use the clock only for eligibility. The output uses the tape timestamp,
calendar and digest, with no wall time or paths.

Each `gelt.etf.forward.v1` book carries the sleeve, basis points, current
holding, target, latest decision, equity and gross SPY equity. The order
is $225 then $450, each at 5, 10 and 15 bps. Exact decimals retain the
money package's fraction encoding. The empty symbol means cash. With 120
closes the latest decision is null. A pending next-open target does not
change the held symbol until an execution session exists.

## Private file contract

Require clean absolute paths outside repositories and reserved state roots.
The existing `snapshotRoot` uses `tapeRoot` to walk directories by descriptor,
reject symlink ancestors and check ownership. Require exact 0700 on the
immediate root. The existing `readPrivate` checks a single-link 0600 regular
file owned by the caller, opens without following links, verifies inode
identity and bounds reads. Limit input to 8 MiB and output to 512 KiB.
Never overwrite the input or an unrecognized prior file.

Serialize cooperating writers with a nonblocking directory lock. Sync a
private same-directory temporary file, recheck directory identity and prior
bytes, then publish with one descriptor-relative rename. First publication
uses RENAME_NOREPLACE so an interruption cannot strand a second link.
Sync the directory. Unchanged output keeps its inode. Atomic visibility
assumes a trusted private directory. A crash can leave a temporary file.
A sync or receipt failure after publication may leave the new ledger visible.

## Evidence

A compiled CLI with an empty environment replayed a generated 126-session
fixture twice with identical receipt and bytes. All six books held GLD
with a pending QQQ target. An unlocked replay exited 1 without stdout and
preserved the ledger. Focused operator tests passed. The architecture
check reported zero unclassified packages, zero inversions and zero new
islands. The single existing Rule L finding belongs to gelt-btc-paper.

The first-publication regression checks single-link ownership, temporary
name removal and refusal to clobber a competing destination.

Run `go test -p 2 -race ./cmd/gelt-shadow-fleet/... ./internal/etfshadow/... ./test/archcheck/...`.
This evidence covers synthetic replay only.
