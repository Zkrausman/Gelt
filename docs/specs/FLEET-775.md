---
ticket: FLEET-775
title: Batch 32 conjunction leaderboard and exact bench comparison
scope: Tier 1 offline Train+Val display and aggregate export
routine: false
blocked_by: [FLEET-771]
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
owner_btc_floor: "0.000207247"
---

## Reading the leaderboard

`pkg/server/cobalt_v2_leaderboard.go` accepts complete 7, 9, 11, 15, 19
and 23-row registries. Batch 32 adds `signedvar_volcap_55_20` with
`macro6_120d` or `macro6_lowvol_60`, each using `invvol` or `fixed_25bp`.
Both venues require the matched 25/25 bp crypto cost profile. The server
marks only the four validated conjunctions. `pkg/server/web/cobalt/terminal.js`
labels them “Signed variance + VolCap” and keeps both venues' 2× ranks
when the fee selector changes.

The optional [FLEET-771](FLEET-771.md) extension is valid on 19 or 23
rows with the same evaluator, source, tapes, exact center record and
metadata pins. Only the original 120d VolCap InvVol center can carry the
26/26 badge. The separate Batch 32 grid does not grant that badge.
The Python producer and the published 15-row comparison are unchanged.

## Comparing the leader

`cmd/gelt-shadow-fleet/bench_export.go` preserves the existing
[decimal flags and four-row summary](FLEET-726.md). The mutually exclusive
`-leaderboard` mode reads one explicit, private comparison through the
same bounded validator. For an operator-supplied synthetic board, run

```sh
"$binary" -op export-cobalt-bench -evidence synthetic \
  -leaderboard "$private/comparison.json" -out "$private/bench32.json"
```

Use absolute paths, an owned 0700 directory, a single-link 0600 input and a
fresh output. The file uses `gelt.cobalt.conjunction-bench.v1`. This is a
standalone comparison, separate from the legacy four-row summary consumed
by `GELT_COBALT_BENCH_SUMMARY`. Stdout retains the digest and safety
receipt. Evidence is an operator assertion. Use `published` only for actual
published comparisons. The exporter cannot authenticate that assertion.

The first row in comparison.v1 is the Coinbase 2× leader. It must be an
evaluated conjunction. Match signed variance and VolCap by ETF variant
and allocator across both venues. Require enforced breakers for all three.
Report each venue's own rank and evaluation, including a different Alpaca
leader. Net and maximum drawdown are percentage points. Differences are
conjunction minus the corresponding row, so negative drawdown differences
mean less drawdown. Subtract exact ratios before formatting each output as
a quoted decimal with 18 places. No rank, badge or export grants authority.

## Evidence

- `pkg/server/cobalt_v2_leaderboard_test.go` checks all six sizes via
  the state endpoint, strict prefixes, bad fees on either venue, altered
  metadata and the historical badge with and without the extra four rows.
- `cmd/gelt-shadow-fleet/bench_export_test.go` covers strict flags, unsafe
  input, non-conjunction leaders, private output, receipt identity, opposite
  venue ranks, explicit zero, recurring ratios and signed differences.
- `pkg/server/testdata/cobalt_v2.cjs` extends the historical aggregate
  with eight invented rows. Two synthetic leaders move the pinned center
  to third. Run `node pkg/server/testdata/cobalt_v2.cjs "$console" "$images" --leaderboard`
  with a standalone Cobalt build and private output directory. Check 23
  rows with and without metadata, 19 and 15 rows, fee changes and withdrawal.
  Capture populated and unavailable desktop 1366×768 and mobile 390×844
  under light and dark browser preferences. Cobalt uses a fixed dark palette.
- Attach the eight exact-head PNGs privately in Linear. Hold the draft for
  explicit owner approval of that commit and green hosted CI. No activation,
  orders, paid calls, raw data access or deployment.
