---
ticket: FLEET-662
scope: read-only options market data
tier3_locked: true
---

# Record an indicative options snapshot

Use a dedicated, existing, owner-only 0700 directory outside Git. Supply
absolute paths without symlinks. The example assumes the two credentials
are already available in the process environment.

```sh
gelt-shadow-fleet -op collect-options --out "/var/lib/gelt/options-snapshots"
```

Alternatively pass `--env-file "/var/lib/gelt/private/options.env"`. Use an
owner-only 0600 regular file under a private directory outside Git, separate
from the output directory. Supply only APCA_API_KEY_ID and
APCA_API_SECRET_KEY as unquoted KEY=value lines. Blank lines and full-line
comments are allowed. The file replaces environment lookup. No automatic
dotenv loading, shell evaluation or credential arguments are supported.

The recorder only requests indicative GET snapshots for SPY, QQQ and IBIT
under https://data.alpaca.markets/v1beta1/options/snapshots. Redirects are
refused. Each root has 20 seconds and up to 50 pages of 100 contracts.
Transient errors get up to three attempts per page with jitter, backoff
and Retry-After handling for 429 and 503. Failure on any root aborts the
collection. Empty or missing quotes cannot satisfy a root.

Expiry must be 14 through 45 calendar days after the UTC start date.
The JSON records that date, feed and symbol-sorted bid, ask and quote
timestamp strings. This is a paginated observation with per-quote times,
without a freshness or simultaneous execution guarantee. Only the SHA-256
and quote count go to stdout. Identical bytes reuse the same 0600
`<sha256>.json` file. Publication uses a synced temporary file and a
no-replace hard link under an exclusive directory lock. A crash may leave
temporary debris. Inspect unexpected files offline before retrying.
Rotate to a fresh private directory before 256 files or 128 MiB, with
8 MiB maximum per file. Never commit snapshots or credentials.

## Implementation and verification

- `cmd/gelt-shadow-fleet/operator.go` and `options.go` handle dispatch,
  standalone GET pagination, private input, inventory validation and publication.
  The existing tapeRoot check accepts only verified empty inert ancestor
  Git markers. Rule L and the broker package remain unchanged.
- `cmd/gelt-shadow-fleet/options_test.go` uses invented fixtures and a
  loopback transport through the operator parser. Run
  `go test -p 2 -v ./cmd/gelt-shadow-fleet/... ./test/archcheck/...`.

No account operation, paid feed, activation or service change is included.
Offline tests cannot establish provider access, entitlement or coverage.
The owner BTC reserve and Tier 3 lock remain unchanged.

The focused offline suite passed on the #467 base. Architecture reported
no new islands, zero findings for M1, M2, W and 17, and the one existing
L finding. The CLI fixtures cover inclusive expiry boundaries, no-follow
redirects, retry exhaustion, late failure, permissions, repository markers,
secret redaction and content-addressed reuse.
