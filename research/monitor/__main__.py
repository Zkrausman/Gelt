"""Write one offline monitor verdict."""
import argparse
import json
from pathlib import Path

from research.datalake import lake
from . import evaluate


def unique(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate field")
    return result


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--input", type=Path, required=True)
    cli.add_argument("--out", type=Path, required=True)
    args = cli.parse_args()
    try:
        if args.input.resolve() == args.out.resolve():
            raise ValueError("choose a separate output")
        data = json.loads(args.input.read_text(encoding="utf-8"), object_pairs_hook=unique)
        lake.write(args.out, lake.encode(evaluate(data)))
    except (ValueError, OSError, ArithmeticError, RecursionError) as exc:
        cli.error(str(exc))


if __name__ == "__main__":
    main()
