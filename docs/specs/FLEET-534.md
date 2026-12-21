---
ticket: FLEET-534
scope: standalone offline libraries
activation: disabled
---

# Structured alerts and operator authentication

- `pkg/notify/router.go` adds eight lifecycle classes, a bounded nonblocking
  queue, rolling per-class limits (default 60/min), exact-event deduplication
  (default one minute, 8192 keys), field redaction and synced JSONL decisions.
  Critical events bypass quiet hours. UTC half-open quiet hours batch counts
  until the next minute tick or event outside the interval. Counts, deduplication
  and queues are in memory. Close drains work but does not replay quiet counts.
  Only supply public operational text and IDs. Redaction is defense in depth.
- `pkg/notify/webhook.go` delivers asynchronously to an optional HTTPS receiver.
  No redirect following. A 429 permits retry. Transport failures, 408 and 5xx
  require an explicit generic recipient idempotency contract. Discord never
  retries ambiguous delivery. Three attempts maximum with 10s per request,
  jitter and Retry-After within 30s. A send decision records intent only.
- `pkg/server/auth/auth.go`, `audit.go` and `README.md` provide the disabled
  guard, credential expiry, trusted peer checks, Origin validation, actor limits,
  append-only action records and proposed FLEET-509 wiring. No route, deployment,
  account access or authority changes. File protection depends on the owner OS.
- `pkg/notify/router_test.go` and `pkg/server/auth/auth_test.go` exercise local
  files, fake transports, simulated requests and clock boundaries. Existing
  notification callers and tests remain unchanged.

## Evidence

Go 1.26.12 focused tests passed with and without race detection using
`go test -p 2 ./pkg/notify/... ./pkg/server/auth/...` and the same command with
`-race`. Focused golangci-lint v2.15.0 reported zero issues. Review and
repository-wide checks are recorded separately against the frozen source.
