---
ticket: FLEET-753
title: Offline indicative options corpus audit
base: 8e7e6b8770c484faa3050323984da3ee3289b966
tier: 1
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
evidence: synthetic
---

## Read-only audit

```sh
gelt-shadow-fleet -op audit-options-corpus -dir "$SERIES" \
  -observed-at-file "$CLOCKS" -contract-terms-file "$TERMS" -close-dte 2
```

Use clean absolute paths outside Git, private 0700 directories and owned
single-link 0600 files. The directory contains only 1–256 canonical
`<sha256>.json` collector captures (8 MiB each, 128 MiB total). Keep both
optional files outside it. Without clocks, the observation is midnight UTC.
For intraday data supply one `filename=RFC3339Nano` UTC observation per
capture as in [FLEET-710](FLEET-710.md). Sort by observation, allow gaps
and reject ties, future quotes or structural errors without partial output.

Each root counts captures containing it. The aggregate counts each file
once. Count stale (prior UTC date or older than 15 minutes), zero and
crossed rows in that order.
Pool all other quotes, including wide and watched markets. Spread drag
is 10,000 × (ask − bid) / ask, following the [entry spread](FLEET-715.md)
denominator. Use exact decimals, average the two middle values for even
samples and use nearest rank for p90. Empty samples report null.

Count every pair of usable strikes per capture, matching root, right and
expiry, at 14–45 UTC calendar DTE above `-close-dte` (default 2, range
2–44). The lower call or higher put is the debit long or credit short.
Candidates require a positive natural premium below width. Cap one
debit at (long ask − short bid) × 100 and one credit at full strike
width × 100, each at most $250 before fees. Never offset collateral
with premium. These counts describe independent quote opportunities.
They imply no fills, spot selection, allocation, exits or qualification.

Eligible pairs additionally require [standard terms](FLEET-725.md) on
both symbols. Only complete coverage of quoted symbols yields
`VERIFIED_STANDARD_CONTRACTS`. Missing, adjusted or incomplete coverage
yields `UNVERIFIED_CONTRACT_TERMS`. Without terms, candidate counts
remain visible and eligible counts are zero. Indicative != OPRA.

## Files and synthetic evidence

- `internal/options/corpus_audit.go` and `corpus_audit_test.go` cover
  pooled and per-root statistics, malformed inputs, nonadjacent strikes,
  exact caps, calls, puts and partial attestations.
- `cmd/gelt-shadow-fleet/main.go`, `options_audit.go` and
  `options_audit_test.go` dispatch the isolated operation and exercise
  the CLI with private fixtures, duplicate flags and mixed operations.
- This spec records the audit conventions. No private market data,
  broker connection, order or spend is required.
