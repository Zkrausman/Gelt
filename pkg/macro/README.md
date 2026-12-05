# Gelt Macro Data Ingestion Engine (`pkg/macro`)

The `pkg/macro` package provides non-blocking, asynchronous ingestion of macroeconomic indicators (e.g. Effective Federal Funds Rate / EFFR) from the Federal Reserve Economic Data (FRED) API.

## Architecture

```mermaid
graph TD
    Engine["Trading Plan Engine"] --> AsyncCall["pkg/macro/macro.go (FetchSeriesAsync)"]
    AsyncCall -- Immediate Return (< 1ms) --> Engine
    AsyncCall --> GoRoutine["Background Goroutine"]
    GoRoutine --> FRED["St. Louis FRED API"]
    GoRoutine --> Cache["Local Macro Cache"]
    Cache --> Channel["MacroData Response Channel"]

    FeatureRegistry["data.FeatureRegistry"] --> Provider["Provider[pkg/macro/provider.go]"]
    Provider --> FRED
```

## Features

- **Asynchronous Non-Blocking Execution**: `FetchSeriesAsync` launches a background goroutine and returns a channel immediately, isolating the main trading thread from network latency.
- **Resilient Fallbacks**: Gracefully serves cached macro series or baseline rate metrics if network or API key is unavailable.
- **Thread-Safe Caching**: Protects macro series state across concurrent strategy evaluations.
- **FeatureProvider Integration**: Includes `FredProvider` (and `RegisterProvider`) which implements the standard `data.FeatureProvider` interface for systematically retrieving continuous macro time series with missing gap forward-filling.

## Educational reporting terminology — documented limits

The following entries describe only what the README text establishes. Unknown means not specified in the cited documentation; it does not describe actual data values or behavior. This note does not authorize execution or live activity.

| Item | Existing documentation | Definition or status |
| --- | --- | --- |
| Measurement units | "Effective Federal Funds Rate / EFFR" (opening paragraph above) | Unknown — measurement unit and numerical scale are not specified. |
| Observation periods | "continuous macro time series" (Features above) | Unknown — observation frequency, reporting interval, and date conventions are not specified. |
| Time-range boundaries | "sub-range queries" ([data README, Features](../data/README.md#features)) | Unknown — whether date boundaries are inclusive or exclusive is not specified. |
| Missing-observation labels | "missing gap forward-filling" (Features above) | Unknown — no reader-facing label distinguishing forward-filled from observed values is specified. |
| Fallback-observation labels | "cached macro series or baseline rate metrics" (Features above) | Unknown — no reporting label for fallback values is specified. |
