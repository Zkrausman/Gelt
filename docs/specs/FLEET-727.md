---
title: "FLEET-727 — Macro-6 Low-Vol Companion in Terminal Cobalt"
pillar: D
risk: ui_pixel_gated
status: draft
scope: offline synthetic loopback UI
tier3_locked: true
route: ROUTE_SHADOW_ONLY
activation: false
---

## Operator contract

Set both absolute paths before starting the standalone Cobalt v2 console.
`GELT_COBALT_ETF_FORWARD` selects the existing `etf.forward.json`.
`GELT_COBALT_ETF_LOWVOL` independently selects `etf.lowvol.forward.json`.
A neighboring file or a query parameter cannot opt in. Changing either
path requires restarting the console. Replacing or withdrawing a file at
the selected path takes effect on refresh.

The companion is a separate shadow simulation outside combined NAV.
It shares the primary ETF clock. A valid pair shows the holding, target
and equity of the $225 book at 5 bp. An empty position means cash.
A dashed UNAVAILABLE row with no position or equity replaces an absent,
unsafe, malformed or mismatched publication. The Tier 3 lock and shadow
route remain visible in both states.

## Changed files and invariants

- `pkg/server/cobalt_v2.go` captures the path once, fingerprints companion
  changes for the existing event stream and includes `etf_lowvol` in
  `GET /api/state`. There are no new endpoints or controls.
- `pkg/server/cobalt_v2_etf_lowvol.go` checks an owned 0700 directory and a
  single-link owned 0600 regular file, rejecting links and reads above
  512 KiB. It checks the primary file and every directory component
  across the barbell read and tape lookup. Both ledgers must match on tape SHA-256 and as-of time.
  The companion requires `gelt.etf.lowvol.forward.v1`, `macro6_lowvol_60`,
  `NOT_QUALIFIED`, the NYSE calendar, Tier 3 lock and shadow route.
  A detached view reuses the six-book validator. Only the selected
  equity crosses the monetary boundary as a two-place WireDecimal.
- `pkg/server/cobalt.html` renders the read-only strip below the primary
  metrics and clears it on a failed refresh.
- `pkg/server/cobalt_v2_test.go` covers opt-in, file safety, missing data,
  cash, malformed ledgers, exact ratio rounding, replacement and recovery.
- `pkg/server/testdata/cobalt_v2.cjs` exercises the sandboxed browser
  through desktop SSE and mobile polling. The four screenshots use the
  standalone server's responses with the earlier preview override off.

## Synthetic verification

The fixed close test combines $200 crypto, $176 primary ETF and $50 reserve
for $426. The separate $174 companion cannot trigger the $425 floor.
A same-date digest mismatch removes only the companion. After an actual
synthetic $425 primary close, the observed breach persists through recovery
and companion replacement. The wire check rounds 523/3 to 174.33.

The review regression swaps the private directory for a second one with
identical displayed values and a different tape during the barbell read.
Restoring the first directory preserves the file inode and change time.
The original file-only check accepted the wrong pair. Tracking the path
components rejects it and the next stable read recovers.

Run from the checkout root with Go 1.26.12. Use the shared heavy-test lock
for Go commands, two processors, disk compiler scratch and disabled VCS
stamping. Use a private temporary output directory outside the checkout.

```sh
go test -race -p 2 ./pkg/server/... ./test/archcheck/...
go build -o "$out/cobalt" pkg/server/cobalt_v2_cmd.go
node pkg/server/testdata/cobalt_v2.cjs "$out/cobalt" "$out"
```

The targeted race run, full standard and race suites, build, vet and
new-findings lint passed. The full suites used `-exec 'env -u GOTMPDIR'`
to keep child fixtures in system temp while compiling on disk. Text-mode
govulncheck passed using the local database dated 2026-12-11.

Sandboxed Playwright passed for both the populated and
wrong-tape UNAVAILABLE states at 1366×768 and 390×844, with no horizontal
overflow, console errors, warnings or requests outside the loopback GET
allowlist. The PNGs stay local and are identified by final commit in the
draft PR. Only explicit owner pixel approval may release the draft hold.
No trading, activation, deployment or qualification is authorized.
