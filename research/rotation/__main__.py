"""Run one offline six-asset rotation comparison."""
import argparse
import json
from pathlib import Path

from research.datalake import lake
from . import CADENCE, replay


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate input field")
    return obj


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--k", type=int, default=2)
    parser.add_argument("--buffer", type=int, default=1)
    parser.add_argument("--cadence", choices=CADENCE, default="weekly")
    args = parser.parse_args()
    try:
        if args.input.resolve() == args.out.resolve():
            raise ValueError("choose a separate output")
        data = json.loads(args.input.read_bytes(), object_pairs_hook=unique)
        report = replay(data, k=args.k, buffer=args.buffer, cadence=args.cadence)
        lake.write(args.out, lake.encode(report))
    except (ValueError, OSError, ArithmeticError, RecursionError) as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    main()
