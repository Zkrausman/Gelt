---
ticket: FLEET-827
issue: 661
scope: Read-only offline verification of four shadow receipts and individual JSONL journals
tier3_locked: true
route: ROUTE_SHADOW_ONLY
owner_btc_floor: "0.000207247"
holdout_accessed: false
---

# Shadow journal integrity and byte limits

Use the existing operator on a synthetic private directory.

```sh
gelt-shadow-fleet -op verify-journal -shadow-root /tmp/fixture/shadow -max-bytes 1048576
```

The set form prints one compact JSON line on success. Missing, unsafe,
over-budget, inconsistent or malformed input returns nonzero with no summary.
It accepts no output file. The [individual JSONL command](FLEET-792.md)
retains its replay, first-error report and optional no-replace output file.
Choose exactly one of `-journal` and `-shadow-root`.

Both forms accept a positive base-10 int64 `-max-bytes` without signs or leading
zeros. The default is 64 MiB. The budget covers logical input bytes, including
commit newlines. It excludes unrelated files and filesystem allocation overhead.
All four sizes must fit before the first receipt read. Equality passes.
The operator never repairs a tail, releases holds or modifies the inputs.

## Required publications

| Relative path | Maximum | Final bytes |
|---|---:|---|
| `barbell-forward/barbell.invvol.forward.json` | 512 KiB | closing brace |
| `barbell-forward/barbell.cappedcore.invvol.forward.json` | 512 KiB | closing brace |
| `barbell-lifecycle/barbell.cappedcore.lifecycle.json` | 64 KiB | closing brace and LF |
| `options-audit/options.ledger.json` | 512 KiB | closing brace and LF |

Require clean absolute paths outside repositories, no symlink components,
owned 0700 private directories and owned single-link 0600 regular inputs.
Reject traversal and paths containing sealed-holdout, gelt-datalake or .env
case-insensitively. Recheck directory and file identities, sizes and file
change times before reporting. No discovery scan or fallback is performed.

The two forward books must describe the same completed history and tapes.
Check UTC bar counts and starts, ETF sessions, drawdown episodes, caps and
locks against the canonical writer format. Validate the capped lifecycle
transition sequence and bind its invvol decision to the exact receipt hash.
The fixed decision gets structural checks only. Its source is outside this set.
The options cohort has a separate, strictly increasing exchange-session clock.
Use its final timestamp as the ledger as_of. Validate event continuity,
reserves, costs, P&L and any unresolved hold with exact money.Decimal values.
No wall clock, market tapes or account reads enter verification.

Check the router's exact BTC reserve constant against 0.000207247.
These receipts contain no owner inventory. Unexpected inventory or floor
fields violate the canonical schemas. Success attests to the configured
floor and receipt consistency only. It grants no trading or launch authority.

## Illustrative output

The sizes and dates below illustrate the wire format.

```json
{"valid":true,"tier3_locked":true,"owner_btc_floor":0.000207247,"permissions_checked":4,"tails_checked":4,"bytes_used":8192,"max_bytes":1048576,"receipts":[{"path":"barbell-forward/barbell.invvol.forward.json","bytes":1024,"as_of":"2025-07-10T00:00:00Z"},{"path":"barbell-forward/barbell.cappedcore.invvol.forward.json","bytes":1024,"as_of":"2025-07-10T00:00:00Z"},{"path":"barbell-lifecycle/barbell.cappedcore.lifecycle.json","bytes":2048,"as_of":"2025-07-10T00:00:00Z"},{"path":"options-audit/options.ledger.json","bytes":4096,"as_of":"2025-02-19T00:00:00Z"}]}
```

## Files and evidence

- `internal/shadowfleet/journal_integrity.go` defines the ordered set, preflight, clocks and summary.
- `internal/shadowfleet/journal_integrity_test.go` exercises exact floor drift, quota preflight, mixed publications and missing commit bytes.
- `cmd/gelt-shadow-fleet/verify_journal.go` pins private inputs, invokes the producer validators and reports the result.
- `cmd/gelt-shadow-fleet/verify_journal_test.go` uses synthetic writers, tampering, redirection, link and replacement fixtures.
- `docs/specs/FLEET-827.md` records the contract and sample.

Focused journal tests passed on the initial fee3d44e checkout. On green
ec5016a4 the uncached race run passed for internal/shadowfleet (7.785 s),
cmd/gelt-shadow-fleet (218.619 s) and test/archcheck (6.155 s). Scoped vet
passed. Lint flagged the fixture restoring directory mode 0700. A local
G302 annotation documents why owner traversal is required, and the new
findings check then reported zero issues. The PR records the final base,
candidate, independent review and verification receipts.
