"""Command line interface for the persistent research corpus."""
import argparse
from contextlib import closing
from pathlib import Path
import sqlite3
import sys
import xml.etree.ElementTree as ET

from research.datalake.lake import encode, write
from . import dedupe, funnel, open_db
from .sweep import ingest, sweep


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--db", type=Path, default=Path("corpus.sqlite"))
    commands = parser.add_subparsers(dest="command", required=True)
    discover = commands.add_parser("discover")
    source = discover.add_mutually_exclusive_group(required=True)
    source.add_argument("--feed-fixture", type=Path)
    source.add_argument("--live-arxiv", action="store_true")
    discover.add_argument("--max-results", type=int)
    commands.add_parser("dedupe")
    commands.add_parser("status")
    commands.add_parser("export-funnel").add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if args.command == "discover":
        if args.live_arxiv and args.max_results is None:
            parser.error("live discovery requires --max-results")
        if args.max_results is not None and not 1 <= args.max_results <= 10000:
            parser.error("--max-results must be 1..10000")
    if args.command == "export-funnel" and args.out.resolve() in {
            Path(str(args.db.resolve()) + suffix) for suffix in ("", "-wal", "-shm")}:
        parser.error("cannot overwrite corpus")
    complete = True
    try:
        with closing(open_db(args.db)) as db:
            if args.command == "discover":
                if args.live_arxiv:
                    complete = sweep(db, args.max_results)
                else:
                    ingest(db, args.feed_fixture.read_bytes(), args.max_results)
            if args.command in ("discover", "dedupe"):
                dedupe(db)
            data = encode(funnel(db))
            if args.command == "export-funnel":
                write(args.out, data)
            else:
                sys.stdout.buffer.write(data)
    except (OSError, ValueError, sqlite3.Error, ET.ParseError) as error:
        parser.exit(1, f"corpus: {type(error).__name__}\n")
    return 0 if complete else 1


if __name__ == "__main__":
    sys.exit(main())
