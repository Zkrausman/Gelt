---
ticket: FLEET-757
title: Private options audit exports and offline receipt fault tests
base: 4a14301d3ea9afb28680e2dd8f1fd4d927a6858e
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

## Private export

```sh
gelt-shadow-fleet -op audit-options-corpus -dir "$SERIES" \
  -observed-at-file "$CLOCKS" -contract-terms-file "$TERMS" \
  -out "$PRIVATE/audit.json"
```

`cmd/gelt-shadow-fleet/options_audit.go` preserves [FLEET-753](FLEET-753.md)
stdout when `-out` is absent. With it, publish the same JSON and final LF
before writing stdout. Use a clean absolute path outside the corpus and
Git in an owned 0700 directory. A new name or a prior canonical private
audit is allowed. Input aliases, links and unrelated files are refused.

The writer locks the directory, stages and syncs a same-directory 0600
file, compares the staged bytes, reopens the parent and checks identity
and change times before one atomic rename. First publication cannot
replace an existing entry. Sync the directory after publication.
`options_audit_test.go` checks permissions, inode replacement, lock
contention, input protection and changes between staging and commit.

## Synthetic fault coverage

Run `go test -race -p 2 -count=1 -run '^TestReceiptChaos757$' -v ./test/chaos_soak`
under the shared test lock. The three cases share one offline CLI build.

- `test/chaos_soak/options_credit_audit_chaos_test.go` tears each capture
  across two credit cycles, restarts in fresh processes and compares
  receipts. A $110 mark cannot close a $100 spread. The refused prefix
  retains $102.60 gross collateral. Audit faults cover prior-day, future,
  malformed, crossed and zero quotes, missing and adjusted terms, links,
  oversize and hash corruption. Refusals preserve the previous export.
- `test/chaos_soak/barbell_episodes_chaos_test.go` projects compiled
  [FLEET-752](FLEET-752.md) receipts above 64 KiB through Cobalt's
  512 KiB reader using in-process GET /api/state. A revised recovery
  passes on a fresh directory and fails against saved history. A valid
  breaker trip preserves every closed episode byte for byte.

No provider, broker, service, sealed data or order access. No pricing,
collateral, replay or Cobalt implementation changes.
