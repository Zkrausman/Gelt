---
ticket: FLEET-740
title: Compare fixed and bounded inverse-volatility forward shadow books in Terminal Cobalt
base: 9debd29367a8ef7a1e708785531d3479994286af
scope: read-only synthetic verification
schema: gelt.barbell.forward.v1
route: ROUTE_SHADOW_ONLY
tier3_locked: true
owner_btc_floor: "0.000207247"
holdout_accessed: false
---

## Scope and files

Under `pkg/server/`, `cobalt_v2.go` captures `GELT_COBALT_BARBELL_FORWARD`
and `GELT_COBALT_BARBELL_INVVOL` independently at startup. The standalone
`cobalt_v2_cmd.go` documents both settings. Each names one absolute file.
The existing GET `/api/state` includes `barbell_forward.fixed` and
`barbell_forward.invvol`. A missing or rejected book returns only
`UNAVAILABLE` for its status. The comparison always includes the shadow
route, Tier 3 lock and separate owner BTC floor. It adds no control routes.

`cobalt_v2_barbell_forward.go` checks the private 0700 directory, single-link
0600 regular file, 64 KiB limit and identities across the no-follow read.
Canonical receipts must match the selected mode, locks, sizing, breaker and
both history anchors. The exclusive UTC end determines the crypto start
and the last completed ETF session on the pinned calendar. Net return in
percentage points equals (published equity in USD − 500) / 5. Wire decimals
preserve cents, three return places and six drawdown places. A tripped
breaker can coexist with holdings.

`cobalt.html` places the comparison after the historical bench. The console
embeds only the forward sections of `web/cobalt/terminal.js` and
`web/cobalt/terminal.css` under its existing nonce policy. Events and
polling refresh both books and clear withdrawn or unreadable values.

## Synthetic evidence

`cobalt_v2_barbell_forward_test.go` builds the producer and feeds invented
ETF and crypto tapes to `simulate-barbell-forward`. On the same 90 bars,
Fixed ends at $444.94 with a tripped breaker and a retained position.
Bounded InvVol ends at $464.88 with its breaker armed. Tests also exercise
warmup zeroes, partial availability, unsafe paths and malformed receipts.

`cobalt_pixels_test.go` and `testdata/cobalt_v2.cjs` run the standalone
console on loopback. Run `go test -tags=cobalt_pixels -p 2 ./pkg/server -run
'^TestCobaltBarbellPixels$' -count=1 -v` for populated and unavailable PNGs
at 1366×768 and 390×844. The browser checks overflow, withdrawal, recovery
and GET-only traffic. The PR records exact-source checks and screenshots.
Independent pixel inspection and owner signoff remain required before merge.
