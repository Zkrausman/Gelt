# Shadow fleet operators

See [dispatch](main.go) and [flag allowlists](operator.go).
Use one `-op` at a time. Keep legacy `-mode replay` and `-spine` separate.

- Inspect with `status`, `verify-invariants`, `digest` or `dossier`.
  `serve-cobalt` serves the dashboard. Never launch services during tests.
- To collect, the actual operations are `collect-bars` (crypto),
  `collect-etf-bars` and `collect-options`. There is no bare `collect`.
  Collection needs separate authorization. Test with injected transports,
  synthetic tapes and zero credentials. Never load or log secrets.
- Only `collect-options` accepts `-watch-file`. Use a clean absolute path,
  owner-only 0700 root outside repos, single-link owned 0600 regular file,
  no symlinks. At most 64 unique SPY/QQQ/IBIT OCC symbols, one per line.
  The `indicative` feed cannot establish OPRA coverage or fills.
- Offline operations include `simulate-etf-shadow`, `replay-options-snapshots`
  and `replay-barbell500`. Keep `qualify-barbell500-holdout` sealed. Do not
  inspect inputs or repeat the single shot. Preserve `tier3_locked: true`
  and `ROUTE_SHADOW_ONLY`. No live or paper orders.

Snapshot replay requires consecutive UTC dates and midnight quotes.
See [FLEET-697](../../docs/specs/FLEET-697.md) before using captures.

From repository root, under the shared heavy-test lock:

```sh
go test -race -p 2 ./cmd/gelt-shadow-fleet/...
```
