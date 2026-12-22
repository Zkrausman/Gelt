# Offline options replay regressions

This package is a deterministic test suite for the existing pure pricing,
supplied-position analytics, portfolio-risk summary, and expiration-payoff
APIs. Its committed SPY-shaped data is **representative synthetic data created
for tests**. It is not a captured chain, licensed market data, provider output,
or evidence of current market conditions.

The fixture deliberately includes a very wide call quote, an old trade that
must not replace the current quote midpoint, and a missing bid with a recent
trade. The replay checks Black-Scholes price and Greek reference values, IV
round trips, put/call parity, midpoint marks, supplied-position risk coverage,
vertical-spread expiration payoffs, and deterministic fail-closed handling of
incomplete position data. Risk output remains descriptive and marked as
caller-supplied and unverified. The five-minute stale-trade threshold is only
a test sentinel boundary; it is not a market freshness rule.

Run the suite offline from the repository root:

```sh
/usr/bin/go test ./test/options_replay
```

An optional local-only recorded capture can be checked separately by setting
`GELT_LOCAL_SPY_OPTIONS_CAPTURE` to a clean absolute file path and running the
single `TestOptionalLocalRecordedCapture` test. The input must use schema
version 1 and provenance `local_recorded_capture` with status
`local_only_not_reviewed`. Unknown and duplicate JSON fields are rejected;
field names must match their exact schema spelling, including case.
files are limited to 4 MiB, and Linux opens each path component relative to a
directory descriptor with `O_NOFOLLOW`. It inspects the final inode through
`O_PATH` before opening regular files for reading, so FIFOs and other special
files are rejected without blocking. Other platforms fail closed for optional
recorded captures. Linux reads the verified inode through `/proc/self/fd` and
fails closed if that interface is unavailable. Do not commit a private capture
or describe it as redistributable without an independent rights review. The
test never contacts a market-data provider or reads credentials.

The committed fixture does not use a real SPY options-chain capture because
no fixture with verified public redistribution rights was present in the
repository.
