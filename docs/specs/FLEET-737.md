---
ticket: FLEET-737
title: Declarative Train+Val barbell replay
scope: Offline synthetic verification
dispatch_base: f4628be1349235991af9fe37a3242fa06431159d
base: 05088ed9f6fa735687b25c020eb0a61882374bf5
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Usage

```sh
gelt-qualify -barbell-manifest testdata/barbell_manifests/barbell500-volcap-lowvol.json \
  -etf-tape "$ETF" -crypto-tape "$CRYPTO" -out "$REPORT"
```

Supply only authorized, isolated Train+Val files in the existing Tape format.
The CLI opens the named files directly. It cannot attest to their provenance.
Omitted split means trainval. Any other split fails before tape access.
Optional SHA-256 pins cover raw bytes including whitespace. Every session
must precede 2025-09-11 UTC, including warm-up and closed-market history.

## Scope and evidence

`cmd/gelt-qualify/main.go` and `manifest.go` dispatch the mode and publish
identical JSON to stdout and optional atomic output. `internal/barbell500/manifest_eval.go`
validates `gelt.barbell.candidate.v1`, the $425 floor, 0.15 peak drawdown
and ordered [1, 2, 3] stress tiers. False audits breaches and true latches
the breaker. The five supported combinations call existing replays directly.

| ETF | Crypto | Allocator | Replay | Crypto entry/exit bp |
|---|---|---|---|---|
| macro6_120d | donchian_55_20 | fixed | ReplayWithMode | 15/25 |
| macro6_120d | volcap_55_20 | fixed | ReplayWithVolCap | 15/25 |
| macro6_lowvol_60 | volcap_55_20 | fixed | ReplayWithLowVol | 15/25 |
| macro6_lowvol_60 | volcap_55_20 | spyscale | ReplayWithSPYScale | 15/25 |
| macro6_lowvol_60 | volcap_55_20 | invvol | ReplayWithInvVol | 25/25 |

ETF fees are 5/5 bp. Batch 23's internal matched control also uses 25/25 bp
for crypto. The fixed reference uses the legacy profile. The three LowVol
examples in `testdata/barbell_manifests/` enforce the breaker.
`docs/research/AGENTS.md` directs future standard experiments to this CLI.

Exit 0 means EVALUATED. The existing strict gates require positive 2× net,
no trips or dust and drawdown below 15% across tiers. A failed gate returns
a FAIL report and exit 1. Invalid input or publication errors return 2.
No outcome grants qualification, promotion or trading authority.

`cmd/gelt-qualify/manifest_test.go` compares complete synthetic CLI results
against all five functions at three tiers, including exact fees, drawdown
and equity. `internal/barbell500/manifest_eval_test.go` checks Audit parity,
strict decoding, raw pins and both cutoff fences. The synthetic checks
measured 0.000000 equity drift in all 15 comparisons. The tagged command
can reuse cached Go tests. A full uncached run exceeded five seconds on
this host, including over seven seconds in pre-existing replay tests.
