"""Generate a tagged synthetic stress tape without contacting any feed."""
import argparse
from pathlib import Path

from . import SCENARIOS, SYMBOLS, export


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--scenario", choices=SCENARIOS, required=True)
    parser.add_argument("--seed", type=int, default=564)
    parser.add_argument("--symbol", choices=SYMBOLS, default="BTC/USD")
    parser.add_argument("--schema", choices=("lake", "shadowfleet"), default="lake")
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    try:
        export(args.out, args.scenario, seed=args.seed, symbol=args.symbol, schema=args.schema)
    except (ValueError, OSError) as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    main()
