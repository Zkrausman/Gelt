---
ticket: FLEET-521
scope: Offline M36 benchmark display
evidence: invented v1 fixture
activation: false
---

# Benchmark leaderboard

Set GELT_LEADERBOARD_FILE before constructing telemetry. GET /replay
reads this optional regular file independently of GELT_REPLAY_FILE.

Use only offline exports suitable for everyone with telemetry access.
The viewer preserves gelt-benchmark-leaderboard/v1 order, ranking only
SCORED rows. Returns, volatility, drawdowns and win rate use percent units.
Sharpe, turnover and equity use three decimal places. Null means unavailable.
SVG panels scale independently by elapsed time and exact value range.
Neither historical benchmarks nor synthetic books prove live performance.

Missing configuration or file leaves the other report visible. Invalid data
returns 422, over 16 MiB returns 413 and read errors return 500. Limits are
256 rows, 1,024 gap notes, three regimes and 65,536 points per row, and 512
characters per exact number. Extra metadata is ignored.

## Files and evidence

- pkg/server/server.go, replay.go, leaderboard.go and replay.html wire
  startup configuration, bounded loading, validation and script-free HTML.
- pkg/server/AGENTS.md records the Gelt#327 fraction formatting escape.
- pkg/server/leaderboard_test.go and testdata/leaderboard.json exercise
  invented v1 results, missing fields, error handling and exact scaling.
- docs/specs/FLEET-521.md records these settings and checks.

`go test -p 2 ./pkg/server/...` passed. Playwright CLI 0.1.25 in Chrome
at 1280 and 375 px showed the invented fixture on the registered route,
one loopback GET and no console errors or warnings. Producer interoperability
is a separate check. No deployment, broker, auth or journal changes.
