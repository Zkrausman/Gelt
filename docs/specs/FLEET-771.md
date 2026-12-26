---
ticket: FLEET-771
title: Terminal Cobalt Batch 31 leaderboard and 120d plateau
scope: Tier 1 read-only Train+Val display
routine: false
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
owner_btc_floor: "0.000207247"
---

## Publication contract

`pkg/server/cobalt_v2_leaderboard.go` accepts complete comparison.v1
registries of 7, 9, 11, 15 or 19 tuples. Batch 31 adds `signedvar_55_20`
on `macro6_120d` and `macro6_lowvol_60`, each with `invvol` and
`fixed_25bp`. Both allocators require 25/25 bp base crypto fees on both
venues. All existing private-file, Train+Val, risk and exact rank checks
still apply. The Python producer and 15-row publication are unchanged.

A 19-row file may include this exact top-level `plateau` object.

```json
{
  "candidate": "barbell500-120d-volcap-invvol",
  "verified": true,
  "neighbors": 26,
  "passed_neighbors": 26,
  "source_sha256": "0d1922bc0fec06e99dd1820c3b85e5fc107ba30d6962f3c2ebaac3e57bca81c0"
}
```

For badged comparisons, `evaluator_sha256` must also match
`3ee96f0e6651c893f9c8c1c553f45b6d678510c2138942804051e3ae12b8bf9b`.
This is the 19-row-capable reference build at `253309a3c2ce09232e04eb65a77dcec2d7a36115`.
The older 15-row binary predates signed variance. Reproduce on Linux amd64
(v1) with Go 1.26.12, `CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$bin" ./cmd/gelt-qualify`
and `sha256sum "$bin"`. A different build requires a reviewed pin update
to carry the badge. Unbadged comparisons keep their existing digest checks.

The source pin identifies the [Batch 31 aggregate](../research/batch31-120d-plateau-and-btc-var.json).
The 26 neighbors exclude the 120/5/20 center and passed the 2× test
on both venues. A separate SHA-256 binds the comparison to the
[reference board](../research/barbell500-unified-trainval-leaderboard.json).
Reproduce it by keeping the tapes and the complete VolCap InvVol center
row, deleting each venue's `rank`, then hashing the compact, sorted-key
JSON array `[tapes, row]` without a newline. Ranks can change as rows join.
The check compares published evidence and does not replay raw data or
authenticate a publisher. Invalid or misplaced metadata makes the board
unavailable. Absence never grants a badge.

`pkg/server/web/cobalt/terminal.js` renders the verified row's badge
beside its allocator and fees. The fee controls only change the displayed
stress results. The badge always describes the original neighborhood.

## Offline evidence and owner gate

- `pkg/server/cobalt_v2_leaderboard_test.go` exercises the read-only state
  endpoint, complete registries with no badge, a synthetic extension of the
  published comparison, wrong fees, altered center or tapes, invalid metadata
  and unsupported sizes. Run `go test -p 2 ./pkg/server -run TestCobaltManifestBoard`.
- `pkg/server/testdata/cobalt_v2.cjs` adds four synthetic signed-variance
  rows to the aggregate. A synthetic first place moves the center to second.
  Playwright checks fee changes, missing metadata, the historical board,
  withdrawal over events and polling, overflow and browser errors.
- Build `pkg/server/cobalt_v2_cmd.go` to an absolute path and run
  `node pkg/server/testdata/cobalt_v2.cjs "$binary" "$output" --leaderboard`
  with an existing private output directory. Capture populated and unavailable
  states at 1366×768 and 390×844 with both light and dark browser preferences.
  The existing Cobalt palette is dark under both preferences.
- Record the exact commit, checks and eight PNGs on the draft PR. Keep it
  in draft pending explicit owner pixel approval of that head. No launch,
  promotion, account or order action is part of this change.
