"""One offline screening attempt. The manifest destination is intentionally inert."""
import argparse
import os
from pathlib import Path
import sqlite3
import stat
import sys

from .generator import cost, intake, symbols
from .ledger import encode, experiment, identity
from .projection import SHA, header, load, roster
from .screener import screen

BAD = (ValueError, TypeError, KeyError, OSError, ArithmeticError, RecursionError, AttributeError, sqlite3.Error)


def arguments(argv):
    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument("command", choices=["run"])
    for name in ("lake", "out-manifests", "ledger", "proposals", "corpus", "alpaca-overlap-lake"):
        parser.add_argument("--" + name, type=Path, required=name in ("lake", "out-manifests", "ledger"))
    parser.add_argument("--manifest-sha256", required=True)
    parser.add_argument("--alpaca-manifest-sha256")
    parser.add_argument("--max-candidates", type=int, default=8)
    return parser.parse_args(argv)


def record_missing(path, rows, family):
    if not rows:
        return
    flags = os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(path, flags, 0o600), "ab") as stream:
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            raise ValueError("expected regular receipt file")
        for row in rows:
            stream.write(encode(dict(row, family=family)))
        stream.flush()
        os.fsync(stream.fileno())


def run(args):
    if not SHA.fullmatch(args.manifest_sha256):
        raise ValueError("invalid manifest pin")
    receipts = args.ledger.with_name("missing_primitives.jsonl")
    if args.ledger == receipts:
        raise ValueError("ledger and receipts must be distinct")
    for path in (args.ledger, receipts):
        if any(src and path.resolve() == src.resolve() for src in (args.proposals, args.corpus)):
            raise ValueError("output aliases an input")
        for root in (args.out_manifests, args.lake, args.alpaca_overlap_lake):
            if root and path.resolve().is_relative_to(root.resolve()):
                raise ValueError("ledger and receipts must be outside data and manifest directories")
    candidates, missing, trials = intake(args.proposals, args.corpus, args.max_candidates)
    family = identity(sorted(c["sha256"] for c in candidates) +
                      sorted(identity(m) for m in missing))
    args.ledger.parent.mkdir(parents=True, exist_ok=True)
    record_missing(receipts, missing, family)
    meta = header(args.lake, args.manifest_sha256, "coinbase")
    overlap_pin = args.alpaca_manifest_sha256 or meta.get("overlap_sha256")
    if args.alpaca_manifest_sha256 and (not args.alpaca_overlap_lake or
            meta.get("overlap_sha256", overlap_pin) != overlap_pin or not SHA.fullmatch(overlap_pin)):
        raise ValueError("invalid overlap pin")
    committed = {k: meta[k] for k in ("source_sha256", "timeframe", "end", "holdout_end")}
    registration = dict(family=family, candidates=candidates, missing=missing, trials=trials,
                        holdout=identity(committed), sealed=committed, projection={k: v for k, v in meta.items() if k != "synthetic"},
                        projection_pin=args.manifest_sha256, protocol="factory.v1",
                        overlap_pin=overlap_pin if args.alpaca_overlap_lake else None,
                        cost_bps={s: cost(s) for s in meta["trainval"]}, stress=[1, 2, 3])
    with experiment(args.ledger, registration) as report:
        report.update(status="NOT_QUALIFIED", family_sha256=family, missing_count=len(missing),
                      qualification="NO_COMPATIBLE_SINGLE_SHOT_QUALIFIER", emitted=0,
                      source="SYNTHETIC" if meta["synthetic"] else "COINBASE_EXCHANGE",
                      cost_evidence="TIER_FLOORS_ONLY", holdout="SEALED")
        try:
            if not candidates:
                raise ValueError("NO_SUPPORTED_RULES")
            if any(c["packet"]["timeframe"] != meta["timeframe"] for c in candidates):
                raise ValueError("mixed or incompatible timeframe")
            required = {s for c in candidates for s in symbols(c["packet"])}
            panel = load(args.lake, meta, required)
            refs = roster(args.lake, meta)
            if refs is None:
                report["roster"] = "ACTIVE_ROSTER_UNPROVED"
            other = None
            if args.alpaca_overlap_lake:
                try:
                    overlap = header(args.alpaca_overlap_lake, overlap_pin, "alpaca")
                    if (any(overlap[k] != meta[k] for k in ("timeframe", "validation", "end", "holdout_end", "synthetic"))
                            or overlap["start"] < meta["start"]
                            or overlap["source_sha256"] == meta["source_sha256"]):
                        raise ValueError("unaligned or identical venue sources")
                    other = load(args.alpaca_overlap_lake, overlap, required)
                    report["overlap_source_sha256"] = overlap["source_sha256"]
                except BAD:
                    report["venue"] = "INVALID_OR_INCOMPLETE_OVERLAP"
            report.update(screen(candidates, trials, panel, other, meta["validation"], refs))
            report["screening"] = "RETROSPECTIVE_TRAIN_VAL_ONLY"
        except BAD as exc:
            report["screening"] = "NOT_SCORED"
            report["reason"] = str(exc) if isinstance(exc, ValueError) else type(exc).__name__
    return report


def main(argv=None):
    try:
        result = run(arguments(argv))
    except BAD as exc:
        result = dict(status="NOT_QUALIFIED", screening="BLOCKED", emitted=0, reason=str(exc))
    print(encode(result).decode().rstrip())
    return 0 if result["screening"] == "RETROSPECTIVE_TRAIN_VAL_ONLY" else 2


if __name__ == "__main__":
    sys.exit(main())
