---
ticket: FLEET-763
title: Closed-loop shadow receipts in the daily digest
base: 6d6c2b75fe2ef9be0d314b8d88ca4088bebb05b3
tier: 1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
options_live_unlock_usd: "2500.00"
evidence: synthetic
activation: false
---

## Operator contract

```sh
gelt-shadow-fleet -op daily-digest -shadow-root /private/shadow \
  -barbell-lifecycle-file /private/reports/lifecycle.json \
  -options-audit-file /private/reports/audit.json \
  -options-compare-file /private/reports/comparison.json
```

`cmd/gelt-shadow-fleet/daily_digest.go` adds three independent JSON and
Markdown summaries. Omitted, absent or rejected inputs leave only
`{"status":"UNAVAILABLE"}` in the affected JSON section. Existing clocks,
manifest pins, route and unlock threshold retain their meaning.

Each path must be absolute and clean, outside Git, with a private owned
0700 parent and single-link owned 0600 regular file. No symlink traversal.
The reader compares canonical producer bytes including one final LF.
It checks the file identity and change time across the bounded read.
Canonical structure and consistency checks cannot authenticate a
coherently rewritten receipt without the original inputs.

- `barbell_lifecycle` accepts up to 64 KiB. Check today's UTC cutoff,
  both modes, locked routes and transition history. Match hashes and
  breaker latches against forward books when present.
- `options_audit` accepts up to 512 KiB. Reconcile SPY, QQQ and IBIT
  counters and pair bounds. Display median and p90 spread drag to two
  decimal places in basis points, with null for absent observations.
- `options_compare` accepts up to 512 KiB. Preserve all three fee
  scenarios and exact dollar amounts. Check capture continuity, credit
  attestation, cycles, fees and final equity. Unverified credit stays null.

## Offline verification

`cmd/gelt-shadow-fleet/daily_digest_closed_loop_test.go` checks isolation,
unsafe paths, malformed bytes, altered evidence and unverified terms.
Its test-only driver runs real CLI dispatch under a virtual UTC clock
and rejects HTTP requests. `test/shadow_e2e/closed_loop_digest_e2e_test.go`
builds the driver offline. A single deadline after compilation covers
synthetic fixture creation, both forward books, all three exports, the
digest, exact fee and equity checks, tampering and missing files.
The budget is under five seconds normally and under fifteen with race
instrumentation. No services, provider data, credentials or orders.
