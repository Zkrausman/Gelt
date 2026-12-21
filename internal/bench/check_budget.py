"""Compare matching offline workload summaries. No machine-specific time limits."""

import argparse
import json
import math
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
FACTOR = 3


def unique_keys(items):
    result = {}
    for key, value in items:
        if key in result:
            raise ValueError(f"duplicate field {key}")
        result[key] = value
    return result


def read_summary(path):
    raw = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_keys)
    if (not isinstance(raw, dict) or type(raw.get("schema")) is not int
            or raw["schema"] != 1 or type(raw.get("full")) is not bool):
        raise ValueError("invalid benchmark schema or workload flag")
    full = raw["full"]
    workloads = {
        "BenchmarkHourly50": ("bars", 50 * (87672 if full else 168)),
        "BenchmarkDaily50": ("bars", 50 * 165),
        "BenchmarkHourlyRollup50": ("daily-bars", 50 * (3653 if full else 7)),
        "BenchmarkFillEquity": ("fills", 1),
        "BenchmarkCompile": ("manifests", 1),
        "BenchmarkFlush": ("flushes", 1),
    }
    rows = {}
    for row in raw["results"]:
        name = row["name"]
        if name not in workloads or name in rows:
            raise ValueError(f"unexpected or duplicate benchmark {name}")
        if (type(row["units_per_iteration"]) is not int
                or (row["unit"], row["units_per_iteration"]) != workloads[name]):
            raise ValueError(f"{name} workload mismatch")
        for field in (
            "iterations", "units_per_second", "sampled_peak_rss_bytes",
            "heap_before_gc_settled_bytes", "heap_after_gc_settled_bytes",
            "heap_bytes_per_unit", "allocs_per_unit", "p50_ns", "p95_ns", "p99_ns",
        ):
            value = row[field]
            if type(value) not in (int, float) or not math.isfinite(value) or value <= 0:
                raise ValueError(f"{name} invalid {field}")
        if not row["p50_ns"] <= row["p95_ns"] <= row["p99_ns"]:
            raise ValueError(f"{name} inconsistent latency percentiles")
        rows[name] = row
    if rows.keys() != workloads.keys():
        raise ValueError("incomplete benchmark suite")
    return full, rows


def check(candidate, baseline=None):
    full, current = read_summary(candidate)
    if baseline is None:
        baseline = HERE / ("baseline_full.json" if full else "baseline.json")
    baseline_full, reference = read_summary(baseline)
    if full != baseline_full:
        raise ValueError("full and scaled runs cannot be compared")
    problems = []
    for name, row in current.items():
        prior = reference[name]
        if row["units_per_second"] < prior["units_per_second"] / FACTOR:
            problems.append(f"{name} throughput slowed by more than {FACTOR}x")
        if row["sampled_peak_rss_bytes"] > FACTOR * prior["sampled_peak_rss_bytes"]:
            problems.append(f"{name} sampled RSS grew more than {FACTOR}x")
        # Compare live heaps, avoiding ratios of tiny post-GC deltas.
        retained = row["heap_after_gc_settled_bytes"]
        if retained > FACTOR * max(row["heap_before_gc_settled_bytes"],
                                   prior["heap_after_gc_settled_bytes"]):
            problems.append(f"{name} severe retained heap growth")
    return problems


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("candidate", nargs="?", type=Path, default=HERE / "latest.json")
    parser.add_argument("--baseline", type=Path)
    args = parser.parse_args()
    try:
        problems = check(args.candidate, args.baseline)
    except (OSError, ValueError, KeyError, TypeError, OverflowError) as exc:
        print(f"Invalid benchmark evidence: {exc}", file=sys.stderr)
        return 2
    if problems:
        print("\n".join(problems), file=sys.stderr)
        return 1
    print("All six workloads within relative throughput and memory budgets.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
