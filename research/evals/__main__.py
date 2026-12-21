"""Grade JSONL extraction traces or compare two offline scorecards."""
import argparse
import json
from pathlib import Path
import sys

from . import grade, harness, regressions


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    score = commands.add_parser("grade")
    score.add_argument("--traces", type=Path, required=True)
    score.add_argument("--golden", type=Path, required=True)
    score.add_argument("--prompt-dir", type=Path)
    score.add_argument("--out", type=Path)
    diff = commands.add_parser("diff")
    diff.add_argument("--baseline", type=Path, required=True)
    diff.add_argument("--candidate", type=Path, required=True)
    args = parser.parse_args()
    try:
        if args.command == "diff":
            dropped = regressions(harness.batch.decode(args.baseline.read_bytes()),
                                  harness.batch.decode(args.candidate.read_bytes()))
            print(json.dumps({"regressions": dropped}))
            return int(bool(dropped))
        card = grade(args.traces, args.golden, args.prompt_dir)
        report = json.dumps(card, sort_keys=True, indent=2) + "\n"
        if args.out:
            args.out.write_text(report, encoding="utf-8")
        else:
            sys.stdout.write(report)
        for finding in card["findings"]:
            print(f"{finding}: prohibited optimization target", file=sys.stderr)
        return int(bool(card["findings"]))
    except (OSError, ValueError, TypeError, KeyError, IndexError, RecursionError) as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    sys.exit(main())
