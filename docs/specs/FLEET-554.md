---
type: Specification
title: Offline strategy benchmarks and relative regression budgets
ticket: FLEET-554
status: synthetic
activation: false
---

# Offline benchmark suite

## Scope and files

- `internal/bench/components_test.go` exercises exact fills, compilation and storage, and checks fixtures.
- `internal/bench/replay_test.go` builds deterministic daily and hourly workloads.
- `internal/bench/metrics_test.go` measures work and writes the JSON summary.
- `internal/bench/.gitignore` excludes local `latest.json`. Measured `baseline.json` and `baseline_full.json` in the same directory are fixed comparison inputs.
- `internal/bench/check_budget.py` compares summaries and `internal/bench/test_check_budget.py` exercises its CLI.
- `docs/specs/FLEET-554.md` records reproduction, scope and evidence.

The suite uses Linux, standard libraries, checked-in manifests and synthetic data. It has no broker, service, spending or activation path.

## Reproduce from the repository root

Use a private disk-backed TMPDIR for the temporary journals. Keep the same filesystem and CPU settings when comparing results. The commands below overwrite only the ignored summary in the checkout. Check each exit status before using its output.

```bash
(
  set -eu
  scratch=$(mktemp -d "$HOME/.cache/gotmp/fleet554.XXXXXXXX")
  trap 'rm -rf "$scratch"' EXIT
  for full in 0 1; do
    flock /tmp/zack-gelt-heavy-tests.lock env TMPDIR="$scratch" GOTMPDIR="$HOME/.cache/gotmp" GOFLAGS=-buildvcs=false GOMAXPROCS=2 GELT_BENCH_FULL="$full" go test -p 2 -timeout=45m -bench=. -benchmem ./internal/bench/...
    python3 -B internal/bench/check_budget.py
  done
  python3 -B -m unittest discover -s internal/bench -p 'test_*.py'
)
```

Each benchmark runs one untimed warmup before Go's adaptive iteration loop. The JSON records iterations and work per iteration. Replay rates count one strategy processing one bar. Percentiles use nearest ranks over the last 4,096 measured steps per worker, or all steps if fewer. Throughput covers each entire iteration including orchestration. Heap allocation counts and bytes are process-wide deltas per unit and include instrumentation. RSS is an estimate from Linux `/proc/self/statm` at the start, at 20 ms intervals and at the end. Short spikes may escape sampling. Live heap snapshots follow forced GC before and after the measured loop.

## Workloads

- The fill benchmark alternates buying and selling 0.01 units at 100.25, charges 25 bp and marks equity using `money.Decimal`. The compiler feeds the offline BTC research fixture to a fresh `rules.Registry.Compile`.
- The isolated flush benchmark appends and syncs one JSONL account, syncs a new snapshot and renames it. It excludes directory sync. The daily replay exercises the production store.
- Daily replay runs five concurrent `shadowfleet.Run` calls in replay mode with ten isolated BRK150 books per call. They share 165 generated BTC/USD days including breakout warmup and reversal. Each run checks every book reached the final bar with current freshness. Daily latency is one complete ten-book invocation. With one measured iteration, the five observations make upper percentiles coarse. Throughput includes state cleanup.
- Production shadowfleet accepts midnight daily bars. The hourly benchmark uses 50 independent goroutines with `rules.Feature.AsOf` close-return lookbacks of 1 through 50 hours and benchmark-local exact account updates. It measures one feature and account update per latency step. This synthetic path omits production persistence. Each worker streams a repeating 100-hour price cycle with prehistory, retaining at most 51 bars and a bounded timing buffer. The default uses 168 hours per strategy. Full mode covers 2016-01-01 through 2025-12-31 UTC inclusive, 87,672 hours each and 4,383,600 strategy-bars per iteration.
- The production rollup uses the same hourly prices. Fixture setup groups the 24 unit-volume observations from 00:00 through 23:00 UTC into one daily OHLCV bar, omitting any incomplete day. Each day carries its midnight start. After a one-day untimed warmup, ten concurrent `shadowfleet.Run` invocations each process five isolated books, with production journal and snapshot writes. The scaled workload processes 7 days per book (350 daily strategy-bars). The full workload processes 3,653 days per book (182,650 daily strategy-bars). Rates count daily strategy-bars, and each latency observation covers a five-book invocation. The fixture conversion is outside timing. Allow a 45-minute test timeout for this disk-intensive run.

`TestHourlyRollup` verifies daily OHLCV across the price-cycle wrap, omission of an incomplete day, acceptance of the completed daily tape and rejection of a non-midnight tape by production replay. Native hourly production replay remains unavailable. The two hourly-source benchmarks separately measure hourly strategy computation and production storage and replay at daily cadence.

## Budget

The checker reads `internal/bench/latest.json` by default or accepts a candidate path and optional `--baseline PATH`. It selects the matching scaled or full baseline, rejects incomplete or mismatched evidence with exit 2, and exits 1 for any throughput below one third of baseline, sampled peak RSS above three times baseline, or post-GC heap above three times both the starting and reference final heap. Exact threefold changes pass. Allocation counts and tail latency remain diagnostic. A finite run can detect severe growth but cannot prove that a process will never leak.

## Recorded evidence

Linux amd64, Intel Core i7-4790K, Go 1.26.12, GOMAXPROCS=2. Both adaptive runs completed six workloads. Scaled hourly computation measured 101,593 bars/s and scaled production replay of aggregated prices measured 464.7 daily bars/s. Full hourly computation processed 4,383,600 strategy-bars in 12.136 s. The production rollup processed 182,650 daily strategy-bars in 232.859 s after warmup.

| Full run | Units/s | p50 / p95 / p99 (µs) | Heap bytes/unit | Allocs/unit | Sampled peak RSS (bytes) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Fill and equity | 38,008.84 | 15.547 / 23.330 / 34.980 | 4,808 | 224.0 | 16,494,592 |
| Compile | 8,565.77 | 80.687 / 191.171 / 294.235 | 23,411 | 540.2 | 17,125,376 |
| Flush | 77.22 | 12,688.001 / 14,009.995 / 16,735.743 | 2,115 | 20.4 | 13,176,832 |
| Hourly strategy computations | 361,194.43 | 4.199 / 11.279 / 20.071 | 1,461 | 72.2 | 37,498,880 |
| Daily bars, latency per ten-book run | 379.97 | 21,688,806.608 / 21,691,611.693 / 21,691,611.693 | 10,457 | 358.0 | 25,350,144 |
| Hourly rollup daily bars, latency per five-book run | 784.38 | 232,748,999.820 / 232,841,364.033 / 232,841,364.033 | 9,575 | 352.0 | 49,676,288 |

Full hourly live heap moved from 2,423,760 to 2,434,256 bytes. The production rollup moved from 983,320 to 471,912 bytes. The largest sampled RSS was 49,676,288 bytes, below the 16 GB target. The host reported 31,757,016 kB of RAM and this run did not impose a 16 GB limit. Cumulative allocations include reclaimed memory.

The focused Go fixture tests and eight Python CLI tests passed. The checker accepted both six-workload outputs against their newly recorded baselines. These initial self-comparisons verify the report format. The CLI tests exercise rejection of simulated slowdown, memory growth, missing or mismatched workloads, nonfinite rates and inflated rollup counts.
