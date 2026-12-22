---
ticket: FLEET-593
title: Preserve Cobalt SVG points on the leaderboard wire
scope: Tier 1 offline serialization
activation: false
status: draft
---

# Leaderboard chart JSON

In `pkg/server/leaderboard.go`, `benchmarkChart.MarshalJSON` writes the SVG
point string under Cobalt's existing first key, `Equity`. The JSON encoder
escapes the points and encodes the remaining fields in declaration order.
The template still reads the same Go field. Scaling, source amounts and
the leaderboard row's exclusion of derived charts are unchanged.

`pkg/server/leaderboard_test.go` pins the seven-point chart bytes returned
by the in-process Cobalt `GET /api/state` handler and the empty chart JSON.
This spec records the offline checks.

## Evidence

On green master `511b437`, `go test -v ./test/archcheck/...` reported one
Rule W finding at `benchmarkChart`. After the change, W fell from **1 to 0**.
M1 and 17 stayed at zero. Both runs reported 12 existing islands and zero
new islands. The checker was unchanged.

A temporary fixture comparison using `testdata/leaderboard.json` found
byte-identical JSON for the complete leaderboard, Cobalt history, first
chart and empty chart before and after the change. The comparison used
Go 1.26.12. The following suites passed offline.

- `go test -p 2 -count=1 -v ./test/archcheck/...`
- `go test -p 2 -count=1 ./pkg/server/... ./test/shadow_e2e/...`
