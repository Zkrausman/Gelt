import argparse
import fcntl
import json
import os
import sys
from datetime import datetime
from pathlib import Path

from . import lake


def run(args, root):
    now = datetime.now(lake.UTC)
    entries = lake.catalog(root)
    lake.provenance(entries)
    reports = lake.audit(root, entries, now)
    if args.command == "sync":
        if any(r["status"] in ("INVALID", "CHECKSUM") for r in reports.values()):
            return dict(status="REFUSED", series=reports)
        if args.rates:
            if (args.provider != "alpaca" or not args.source or not args.source.strip()
                    or args.symbol or args.timeframe or args.start):
                raise ValueError("rates require source only")
            entries["rates"] = lake.store(root, lake.yields(args.rates), source=args.source,
                                         units="annual_decimal", fetched_at=lake.stamp(now))
        else:
            if args.source:
                raise ValueError("unexpected source")
            start = lake.parse(args.start) if args.start else None
            for symbol in args.symbol or lake.SYMBOLS:
                for frame in args.timeframe or lake.STEPS:
                    rejected = lake.sync(root, entries, symbol, frame, start, now, args.provider)
                    if rejected:
                        return dict(status=rejected["status"], published=False,
                                    series={symbol + ":" + frame: rejected})
        lake.publish(root, entries)
        reports = lake.audit(root, entries, datetime.now(lake.UTC))
    if not entries:
        return dict(status="EMPTY")
    states = {report["status"] for report in reports.values()}
    status = next(s for s in ("CHECKSUM", "INVALID", "GAP", "PASS") if s in states)
    if args.command == "export-manifest" and status == "PASS":
        if not entries.keys() - {"rates"}:
            return dict(status="NO_BARS")
        return dict(status=status, schema_version=1, series=entries, split=lake.split(entries))
    if args.command == "status":
        for key, report in reports.items():
            report.update(entries[key])
    return dict(status=status, series=reports)


def main():
    parser = argparse.ArgumentParser(description="UTC market data lake")
    sub = parser.add_subparsers(dest="command", required=True)
    for action in ("audit", "status", "export-manifest", "sync"):
        cmd = sub.add_parser(action)
        cmd.add_argument("--dir", type=Path, default=os.getenv("GELT_DATA_DIR") or ".gelt/lake")
    cmd.add_argument("--provider", choices=lake.PROVIDERS, default="alpaca")
    cmd.add_argument("--start", help="aligned ISO UTC timestamp for new series")
    cmd.add_argument("--symbol", choices=lake.SYMBOLS, action="append")
    cmd.add_argument("--timeframe", choices=lake.STEPS, action="append")
    cmd.add_argument("--rates", type=Path, help="local CSV or JSON, replaces rates only")
    cmd.add_argument("--source", help="public rates provenance")
    args = parser.parse_args()
    root = args.dir
    try:
        if args.command == "sync":
            root.mkdir(parents=True, exist_ok=True)
            with (root / ".lock").open("a") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX)
                result = run(args, root)
        else:
            result = run(args, root)
    except lake.CatalogError:
        result = dict(status="CHECKSUM")
    except (ValueError, TypeError, KeyError, AttributeError, OverflowError, RuntimeError,
            OSError, IndexError) as exc:
        result = dict(status="ERROR", failure=type(exc).__name__)
    print(json.dumps(result, sort_keys=True))
    return 0 if result["status"] == "PASS" else 1


if __name__ == "__main__":
    sys.exit(main())
