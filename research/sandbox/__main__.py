"""Write a deterministic research review outside the companion tree."""
import argparse
from pathlib import Path

from research.datalake import lake
from . import analyze


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--root", type=Path, required=True)
    cli.add_argument("--trace-sha256", required=True)
    cli.add_argument("--as-of", required=True)
    cli.add_argument("--out", type=Path, required=True)
    args = cli.parse_args(argv)
    try:
        root = args.root.absolute()
        if args.out.resolve().is_relative_to(root.resolve()) or args.out.is_symlink():
            raise ValueError("choose an external report path")
        report = analyze(root, args.trace_sha256, args.as_of)
        lake.write(args.out, lake.encode(report))
        return int(not report["complete"])
    except (OSError, ValueError, OverflowError, RecursionError, RuntimeError) as exc:
        cli.error(str(exc))


if __name__ == "__main__":
    raise SystemExit(main())
