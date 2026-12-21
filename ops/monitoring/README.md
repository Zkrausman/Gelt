# Gelt metrics and alert examples

These examples are offline. No route is mounted and no rules are installed. The handler has no authentication layer. Keep financial telemetry private. Any future integration needs an independently approved access boundary.

## In-process example

From Go code within this module, import `gelt/internal/metrics`, `net/http/httptest` and `testing`. This example uses synthetic data without opening a socket.

```go
func TestExample(t *testing.T) {
    var e metrics.Exporter
    err := e.Publish(metrics.Snapshot{
        Feeds: []metrics.Feed{{Alias: "btc_usd", Gaps: 1, LagSeconds: 12}},
        Books: []metrics.Book{{Slot: 1, EquityUSD: "1000.25", DrawdownBPS: 40}},
        LifecycleTransitions: 3,
    })
    if err != nil {
        t.Fatal(err)
    }
    w := httptest.NewRecorder()
    e.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
    if w.Code != 200 {
        t.Fatal(w.Code)
    }
}
```

Publish complete snapshots with cumulative counters since producer startup. Use observed values for every scalar, including the breaker state. Omit unknown feeds and books. Report lag from the end of the last completed bar, and drawdown as positive basis points below peak. Refresh lag on every publication even when the feed stops. Equity accepts plain signed decimal text with up to 18 integer and 18 fractional digits, without a leading plus, redundant integer zeros, exponents or fractions. The exporter preserves those digits. Prometheus may round values during ingestion.

Only `btc_usd` and `eth_usd` are valid feed aliases. Assign each book a stable slot from 1 through 64, rendered as `01` through `64`. Keep the mapping private and stable across restarts. Reusing a slot combines histories. The maximum per target is 136 series, comprising two measurements for each feed and book plus four unlabelled scalars. Never pass names, raw identifiers, timestamps, credentials or URLs as labels.

The first scrape before publication returns 503. A rejected update returns a fixed error and leaves the previous snapshot intact. A successful scrape alone cannot establish freshness. Producers must track rejected updates and stale publication independently. Missing individual book or feed series need separate inventory checks. The constant Tier 3 lock signal describes the library invariant and cannot attest to external account state.

## Example alert policy

[alert_rules.yml](alert_rules.yml) assumes a Prometheus job named `gelt`, unique job and instance pairs, regular scrapes and hourly bars. Adjust cadence and thresholds to the monitored workload before considering deployment. Counter increases use Prometheus window estimates and account for observed resets. Rules without a hold fire on evaluation. Alerts grant no authority to trade, change limits, reset a breaker or activate a service.

| Alert | Condition | Operator action |
| --- | --- | --- |
| GeltScrapeUnavailable | Target down or entire job absent for 2 minutes | Check discovery, access and whether a snapshot was published. Compare with expected targets. |
| GeltTier3LockMissing | Successful scrape without a lock sample equal to 1 | Treat as a critical integrity issue. Halt escalation and notify the owner. |
| GeltFeedGap | Gap count increased over 15 minutes | Inspect source continuity and missing completed bars before trusting decisions. |
| GeltBarLag | Lag above 3,900 seconds for 5 minutes | Compare the latest completed hour with source availability and publication time. |
| GeltBookEquityNonpositive | Equity at or below zero for 2 minutes | Reconcile the affected book’s balances, marks and fees. |
| GeltBookDrawdown | Drawdown at least 1,000 bps for 5 minutes | Verify peak equity and current marks. Escalate the loss for risk review. |
| GeltLifecycleChurn | At least 10 estimated transitions over 15 minutes | Review transition receipts for repeated reversals and compare with expected fleet size. |
| GeltNotifyFailures | Failure count increased over 15 minutes | Verify the notification channel independently and check for missed notices. |
| GeltCircuitOpen | Breaker equals 1 | Preserve the halt, identify the trigger and reconcile outstanding exposure. |

For offline syntax validation with an existing Prometheus toolkit, run `promtool check rules ops/monitoring/alert_rules.yml` from the repository root.
