---
ticket: FLEET-846
issue: 703
scope: Offline comparison of three frozen forward receipts
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
---

# ER(20) forward companion audit

Run once per mode against a private, frozen export. Supply the expected
exclusive UTC midnight independently of the receipts. This example uses
the synthetic date from the tests.

```sh
python3 -IS ops/fleet/er20_companion_audit.py \
  --forward-dir /absolute/path/to/private/forward \
  --mode fixed --as-of 2025-07-03T00:00:00Z
```

## Input contract

| Book | Fixed filename | InvVol filename |
| --- | --- | --- |
| v1 | `barbell.forward.json` | `barbell.invvol.forward.json` |
| LowVol capped core | `barbell.cappedcore.forward.json` | `barbell.cappedcore.invvol.forward.json` |
| ER20 capped core | `barbell.er20.cappedcore.forward.json` | `barbell.er20.cappedcore.invvol.forward.json` |

- Choose `fixed` or `invvol`. Each filename binds its producer strategy and
  mode. The auditor reads only the three selected entries. A shared stale
  cutoff fails even when all three agree. Freshness depends on the supplied
  cutoff, independent of the system clock and file modification times.
- The caller must own the 0700 directory and its regular, single-link 0600
  files. Each must contain 1–524288 bytes. The reader uses `O_NOFOLLOW`
  throughout, pins entry identities before reading and rechecks the
  directory, metadata and file contents before returning a report.
- Require compact, field-ordered UTF-8 `gelt.barbell.forward.v1` JSON.
  Reject duplicate keys, floats, nonfinite values and unexpected fields.
  Require identical dates, bar counts and both lower-case tape SHA-256s.
  The two legacy receipts pass through their existing readers unchanged.
  Only original v1 permits omission of the drawdown episodes.
- All three must be active, untripped, above $425 with $50 reserved,
  `NOT_QUALIFIED`, `ROUTE_SHADOW_ONLY` and boolean `tier3_locked: true`.
  Validate sleeve caps, holdings, coverage and episode accounting.
  Only ER20 can have the exact opening fee trough on day zero with
  sufficient ETF history. Warmup and halted books cannot pass this audit.
- ER20 alone must carry the strings `owner_btc_floor="0.000207247"` and
  `hard_stop_usd="425.00"`. The producer forbids both fields on v1 and
  LowVol capped core. Neither legacy receipt independently proves a floor.

## Output contract

Exit 0 emits one JSON object on stdout. `ALIGNED` means the supplied
receipts passed these comparisons. The report binds each original file by
SHA-256 and subtracts the indicated reference equity from ER20 in exact
integer cents. USD strings always have two decimal places. Tape hashes are
compared as declarations. The auditor does not open tapes, reconstruct
positions, probe services or accounts, read credentials, or contact a network.
The result grants no qualification, activation, trading or spending authority.

Exit 1 emits a generic refusal on stderr and leaves stdout empty if any
required evidence is missing, unsafe, stale, inconsistent or malformed.
Invalid command syntax exits 2. The following synthetic result is formatted
for readability.

```json
{
  "as_of": "2025-07-03T00:00:00Z",
  "crypto_tape_sha256": "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
  "equity_usd": {
    "er20": "520.11",
    "lowvol_capped_core": "520.10",
    "v1": "535.61"
  },
  "er20_minus_lowvol_capped_core_usd": "0.01",
  "er20_minus_v1_usd": "-15.50",
  "er20_policy": {
    "hard_stop_usd": "425.00",
    "owner_btc_floor": "0.000207247"
  },
  "etf_tape_sha256": "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
  "mode": "fixed",
  "receipt_sha256": {
    "barbell.cappedcore.forward.json": "89bf3dfbc379bf5b1864ea8cfcddb507df167d99773f532e06066bea0e2beb45",
    "barbell.er20.cappedcore.forward.json": "ae6c2d7041680bc30f2874b748c73836a9da86658add616bf4c18d4ae81f4bd5",
    "barbell.forward.json": "607311ef2a81240f760465e173c2a463f571b07e9a4504ecae046b39f0884503"
  },
  "route": "ROUTE_SHADOW_ONLY",
  "schema": "gelt.barbell.er20_companion_audit.v1",
  "status": "NOT_QUALIFIED",
  "tier3_locked": true,
  "verdict": "ALIGNED"
}
```

## Changed files and evidence

- `ops/fleet/er20_companion_audit.py` implements the read-only CLI.
- `ops/fleet/test_er20_companion_audit.py` exercises both allocation modes
  with synthetic private fixtures, including the unchanged legacy readers,
  exact cent differences, mixed modes, gate violations, invalid JSON,
  calendar and tape drift, link and permission errors and mid-read changes.
- `docs/specs/FLEET-846.md` records the contract and sample. The forward
  producer, existing readers and 1,000-line healthcheck remain unchanged.

Run `python3 -m unittest discover -s ops/fleet -p 'test_*.py' -v` and
`python3 scripts/diff_guard.py BASE HEAD` from the repository root with
the two committed revisions. The PR records the exact revisions and results.
