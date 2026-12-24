---
ticket: FLEET-731
title: "Cobalt input parity and stable shared directory checks"
base: 70ab6d53e3c8f2a96006542066d6ec71c52d7d93
pillar: B
risk: routine
scope: offline fleet templates and read-only publication checks
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
---

## Startup contract

The repository template `ops/fleet/systemd/gelt-shadow-cobalt.service`
starts with a cleared environment. Each quoted assignment uses the same
systemd home prefix, `%h/.local/state/gelt-shadow/`.

| Variable | Path below the prefix |
|---|---|
| `GELT_COBALT_ETF_FORWARD` | `etf-forward/etf.forward.json` |
| `GELT_COBALT_OPTIONS_DIR` | `options-snapshots` |
| `GELT_COBALT_ETF_LOWVOL` | `etf-forward/etf.lowvol.forward.json` |
| `GELT_COBALT_BENCH_SUMMARY` | `bench/cobalt.bench.json` |

These four assignments supersede the earlier two-assignment description
in the fleet runbook. The loopback address stays `127.0.0.1:8090`.
No live units, HTML, routes, collectors, timers or deployment steps change.

## Health checks

`ops/fleet/healthcheck.py` pins the complete Cobalt service bytes to
SHA-256 `44f12799626b2160a7562bc9b6632ab156b145893f0e5122282f3ca6df9c4876`.
The other seven pins stay fixed. The `--templates` probe independently
checks the ordered startup assignments, verifies ETF path metadata,
keeps the options check metadata-only and validates an optional bench
summary under the invoking user's home.

`--all-clocks` uses the explicit shadow root. With no bench publication,
the original check set remains intact. A present summary adds
`checks.cobalt_bench`. An invalid summary fails overall health without
changing ETF freshness, companion integrity or the other clock checks.
The environment file remains excluded by identity. Neither command
enumerates the bench directory or prints summary contents.

The directory walk rejects links and traversal. An empty legacy 0755
directory leaves health unchanged. When the summary exists, its bench
directory must belong to the effective user with mode 0700. The file
must be a single-link regular file owned by that user with mode 0600,
between one byte and 64 KiB inclusive. Checks compare the observed file
to the opened descriptor and revalidate its identity, size, permissions
and change time after reading. Withdrawal during a read fails the check.

The Cobalt v1 contract requires `gelt.cobalt.bench.v1`, `NOT_QUALIFIED`,
`tier3_locked: true`, `ROUTE_SHADOW_ONLY` and the separate owner BTC floor
of 0.000207247. The fixed historical labels and four result rows match
the console. Decimal and ratio strings are checked as exact fractions
before display rounding. The summary is descriptive. It grants no trade
or promotion authority and requires no access to source datasets.

## Primary identity

`pkg/server/cobalt_v2_etf_lowvol.go` compares the complete primary path
before and after the barbell read. Shared ancestors must retain their
device and inode. Creating a sibling can legitimately change directory
size and ctime, including on /tmp. The private 0700 leaf directory and
0600 primary file still require `clockUnchanged` for both entries. That
preserves rejection of in-place edits, file replacements and a directory
moved out and back during the read. Invalid identity yields `UNAVAILABLE`
for the companion. Primary valuation and breaker logic are unchanged.

## Offline evidence

- `ops/fleet/test_healthcheck_edges.py` covers absent, valid, malformed,
  linked, replaced, oversized and wrong-mode publications, exact bounds,
  independent clocks and exclusion of the reserved environment file.
- `ops/fleet/test_fleet_ops.sh` checks a disposable unit tree with an inert
  environment recorder and the real offline `export-cobalt-bench` command
  on invented numbers. It never starts a listener.
- `pkg/server/cobalt_v2_test.go` creates a sibling concurrently inside the
  identity interval and verifies the parent metadata actually changed.
  The test failed on the original implementation. The fixed isolation
  and state tests passed 25 times each with the race detector. The
  isolation test also passed 100 consecutive runs without it.

The following commands passed using synthetic fixtures and a temporary
home. All Go suites and the shell build ran under the shared test lock.

```sh
python3 -m unittest ops/fleet/test_healthcheck_edges.py
bash ops/fleet/test_fleet_ops.sh
go test -race -p 2 ./pkg/server/... ./test/archcheck/...
```

These checks establish repository behavior only. Installed units, live
journals, providers and runtime state were outside the verification scope.
