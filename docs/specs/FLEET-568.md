---
ticket: FLEET-568
title: Standalone OpenMetrics snapshot exporter
scope: offline library and alert examples
activation: false
---

# Standalone OpenMetrics snapshot exporter

## Scope and files

- `internal/metrics/exporter.go` implements a standard-library snapshot publisher and read-only HTTP handler.
- `internal/metrics/exporter_test.go` exercises the public API with synthetic snapshots and in-process requests.
- `ops/monitoring/alert_rules.yml` provides nine example alerts.
- `ops/monitoring/README.md` documents input conventions, limitations, thresholds and operator actions.
- `docs/specs/FLEET-568.md` records the contract and evidence.

No route registration, network listener, deployment, runtime wiring or dependency changes are included.

## Invariants

`Exporter.Publish` validates the entire snapshot and renders independent text before a mutex-protected replacement. Rejection preserves the last good snapshot and returns a constant error. The producer must separately monitor publication freshness. Scrapes read a complete immutable string. Before publication, GET returns 503. Only GET on `/metrics` can return metrics. Other methods on that path return 405 and other paths return 404.

OpenMetrics 1.0 counter samples use the `_total` suffix. Family metadata uses the base name. Successful scrapes always include `gelt_tier3_locked 1` and end with `# EOF`. Two fixed feed aliases, 64 numeric book slots and four scalar samples cap cardinality at 136 series per target. No arbitrary labels, request data, diagnostic text or logs enter the output. Finite nonnegative lag and drawdown gauges use Go float formatting. Equity uses bounded plain decimal text. No pricing or trading decisions depend on this projection.

## Verification

```bash
GOTOOLCHAIN=go1.26.12 GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 go test -p 2 ./internal/metrics/...
```

Passed with synthetic tests covering exact output and content type, alias rejection, duplicate and excess series, nonfinite values, injection attempts, immutable snapshots, the Tier 3 invariant, read-only handling and concurrent publication. The tests use HTTP recorders only. They establish neither production freshness nor delivery of any alert.

Additional local validation used temporary fixtures outside the committed suite. An OpenMetrics parser (0.21.1) accepted eight families in both the empty and maximum snapshots, with 4 and 136 samples respectively. Promtool 2.53.5 accepted all nine rules and passed 11 rule cases covering each alert firing and the missing and healthy lock scenarios. Focused lint reported zero issues.
