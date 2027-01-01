---
ticket: FLEET-945
issue: https://github.com/Zkrausman/Gelt/issues/897
base: 725637bbe58b3c2f1c60dd32c9623bb369b29731
scope: Tier 1 offline synthetic chain verification
tier3_locked: true
holdout_accessed: false
---

# Verify a synthetic decision, fill and settlement log

Run `gelt-books-fixture -audit-chain FILE` on a local synthetic JSONL file.
Success writes a single JSON object with the entry count, final SHA-256
(`head_hash`) and `tier3_locked: true`. A refused file or record exits
nonzero with a diagnostic on stderr and no partial summary.

The check establishes internal consistency of the supplied records only.
A valid prefix and a completely rewritten chain can both pass. Authenticity
and completeness require an independently trusted anchor, such as a recorded
entry count and head hash. This mode never validates execution economics,
infers missing lifecycle events, submits orders or releases funds.

## Wire format

Each record uses compact UTF-8 JSON in the following field order.

| Field | Rule |
| --- | --- |
| `seq` | Integer starting at 1 and advancing by one |
| `event_type` | `decision`, `fill` or `settlement` |
| `timestamp` | Nondecreasing RFC3339 UTC instant with `Z` or `+00:00` and optional 1–9 digit fractional seconds |
| `idempotency_key` | Nonblank string, unique by exact value throughout the file |
| `tier3_locked` | Boolean true |
| `prev_hash` | 64 zeros at genesis, then the preceding entry hash |
| `payload` | JSON object with event-specific synthetic data |
| `entry_hash` | Lowercase hexadecimal SHA-256 of the record with this member omitted |

Use Go `encoding/json.Marshal` escaping and recursively sorted payload
object keys. Preserve array order and exact JSON number tokens. The hash
includes the closing brace and excludes the line ending. The complete
record must match its canonical serialization, rejecting extra members,
duplicates, field aliases and trailing content. Separate records with LF
or CRLF. The final newline is optional. Blank records fail.

The file must be nonempty and at most 8 MiB including line endings.
Each record is at most 64 KiB excluding its terminator. The existing
fixture opener checks raw and absolute paths for sealed holdouts and
cutoff dates, rejects traversal and links, and requires a regular file.

## Changed files and evidence

- `internal/audit/chain_verifier.go` implements bounded stream verification.
  `internal/audit/chain_verifier_test.go` covers rehashed rule violations,
  precision, stream failures, size limits and the valid-prefix limitation.
- `cmd/gelt-books-fixture/main_linux.go` dispatches the standalone flag to
  `cmd/gelt-books-fixture/audit_chain_linux.go` before normal fixture loading.
  `cmd/gelt-books-fixture/audit_chain_linux_test.go` exercises the executable
  with independent Python hashlib vectors and checks refusal paths.
- `docs/specs/FLEET-945.md` records the format and verification scope.

Run the following scoped checks from the checkout root. The PR records
the frozen revisions, independent review and hosted gate results.

```sh
go test -p 2 -count=1 ./internal/audit ./cmd/gelt-books-fixture
go test -race -p 2 -count=1 ./internal/audit ./cmd/gelt-books-fixture
python3 scripts/diff_guard.py 725637bbe58b3c2f1c60dd32c9623bb369b29731 HEAD
```
