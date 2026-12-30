"""Evaluate one pinned local Batch 21 normalized bundle offline."""
import argparse
from fractions import Fraction
import os
from pathlib import Path
import re
import sys
import tempfile

from research.campaigns import batch21_vintage_macro_signals as batch
from research.datalake import vintage_ingest as ingest
from research.datalake.vintage_cftc import require
from research.factory.ledger import decode, encode


def check_path(path):
    # Include the working directory for relative paths. Check names before any I/O.
    name = path.as_posix()
    require("sealed-holdout" not in name.casefold(), "sealed path")
    dates = re.findall(r"(?=(\d{4})[-_./](\d{1,2})[-_./](\d{1,2}))", name)
    dates.extend(re.findall(r"(?=(\d{4})(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01]))", name))
    for year, month, day in dates:
        require((int(year), int(month), int(day)) < (2025, 9, 11), "dated path")


def markdown(report):
    lines = [
        "# Batch 21 quarterly stability",
        "",
        f"**{report['status']} · {report['route']} · {report['evidence']}**",
        "",
        f"Exclusive cutoff `{report['cutoff_utc']}` · holdout_materialized=false · tier3_locked=true",
        "",
        f"CME Bitcoin {report['contract_code']} ({report['contract_size_btc']} BTC). "
        "CPIAUCNS first prints enter decisions only after release day.",
        "",
        f"Normalized SHA-256 `{report['normalized_sha256']}`",
        "",
        "Compare each omission with the full run at the same per-side cost.",
        "",
        "| Omitted quarter | Stress | Sleeve | Side bp | Net return | Max drawdown | Fees USD | Trips |",
        "|---|---|---|---:|---:|---:|---:|---:|",
    ]
    for label, scenarios in {"Full": report["full"], **report["leave_one_quarter_out"]}.items():
        for tier, runs in scenarios.items():
            for row in [runs["btc"], *runs["etf"]]:
                lines.append(
                    f"| {label} | {tier} | {'+'.join(row['symbols'])} | {row['side_bp']} "
                    f"| {float(Fraction(row['net_return'])):.4%} "
                    f"| {float(Fraction(row['max_drawdown'])):.4%} "
                    f"| {float(Fraction(row['fees_usd'])):.4f} | {row['trips']} |")
    return "\n".join(lines) + "\n"


def run(bundle, pin, out):
    bundle, out = bundle.absolute(), out.absolute()
    check_path(bundle)
    check_path(out)
    ingest.local_path(out)
    require(not os.path.lexists(out), "existing destination")
    raw = ingest.checked(bundle, pin, batch.MAX_BYTES)
    report = batch.evaluate(decode(raw), stress=True)
    report.update(schema="gelt.vintage.eval.v1", normalized_sha256=pin)
    with tempfile.TemporaryDirectory(dir=out.parent) as folder:
        stage = Path(folder)
        (stage / "report.json").write_bytes(encode(report))
        (stage / "report.md").write_text(markdown(report), encoding="utf-8")
        require(not os.path.lexists(out), "existing destination")
        stage.rename(out)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--bundle", type=Path, required=True, help="normalized.json with both opens")
    parser.add_argument("--sha256", required=True, help="trusted normalized_sha256 from ingest receipt")
    parser.add_argument("--out", type=Path, required=True, help="new private report directory")
    args = parser.parse_args(argv)
    try:
        run(args.bundle, args.sha256, args.out)
    except (OSError, ValueError, TypeError, OverflowError, RecursionError):
        sys.exit("NOT_SCORED: invalid local bundle, pin, quarter coverage or destination")


if __name__ == "__main__":
    sys.addaudithook(batch.offline)
    main()
