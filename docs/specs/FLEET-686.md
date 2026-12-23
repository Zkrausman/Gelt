---
ticket: FLEET-686
status: draft
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Barbell in Terminal Cobalt

The loopback operations console projects a hypothetical $500 model in
GET /api/state under `barbell500`. The model has no account, funding,
execution, halt or unlock authority. No changes to owner inventory,
services, launch flags or routes.

## Inputs and interpretation

* Set `GELT_COBALT_ETF_FORWARD` before constructing the console to opt
  in with a clean absolute path ending in `etf.forward.json`. Without
  this setting the ETF sleeve is unavailable, even beside a configured
  fleet export. The console captures the setting once for both state
  and events. No launcher or unit supplies it here. Walk directories
  without following links. Require an owner-private 0700 ETF directory
  and 0600 single-link regular file, at most 512 KiB. Read the opened
  identity and reject ambiguous JSON. No path comes from the request.
* Use the locked shadow v1 Macro-6 $225 book at 5 bp from the six
  sleeve/cost combinations. Empty held or target means cash. The
  publication clock is as_of. Use the producer's NYSE calendar for
  the completed session and the latest weekday 22:05 UTC tick for
  freshness. Publication checks do not authenticate the underlying tape.
* FLEET-669 publishes two independent $10,000 Donchian books. The
  display assumes $112.50 in each. Multiply their combined equity by
  225/20000 after checking both legs and the expected UTC bar date.
  This return proxy cannot reproduce FLEET-677 single-position trading.
* Add the ETF mark, crypto proxy and fixed $50 reserve only for current
  matching close dates. Show individual source statuses independently.
  No carry across mismatched market dates. No missing value becomes
  cash. Recheck clock boundaries on the event stream.
* Observed drawdown measures exact NAV against the highest aligned NAV seen
  by this console over consecutive UTC close dates. First observation, a
  skipped day or process restart starts a new window. Individual book peaks
  cannot establish a continuous lifetime high. No pre-start history is
  inferred. Flag an observed NAV at or below $425 or an observed drawdown
  of at least 15% before rounding. On recovery, retain the first observed
  breach and date in process memory. Suppress the badge state for
  unavailable or misaligned inputs. Without an observed breach the breaker
  remains unknown. Values are display strings at two places.

## Files and verification

- `pkg/server/cobalt_v2.go` and `pkg/server/cobalt_v2_sources.go` serve
  the summary and refresh fingerprint. `pkg/server/cobalt.html` contains
  the nonce-protected operations template, CSS and JS. The separate
  historical dashboard assets are unchanged.
- `pkg/server/cobalt_v2_test.go` covers synthetic clock, rational, file,
  route and inclusive threshold cases. Run
  `go test -race -p 2 ./pkg/server/... ./test/archcheck/...`.
- `pkg/server/testdata/cobalt_v2.cjs` exercises the standalone loopback
  binary. Build `pkg/server/cobalt_v2_cmd.go` and pass the absolute binary
  and a screenshot directory to the script. The populated visual fixture
  supplies a fixed synthetic API block to isolate rendering from wall time.
  The missing-source view uses the server response directly. Capture both
  at 1366×768 and 390×844. Keep this spec and PR in draft for owner review.
