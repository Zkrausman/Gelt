"""Offline SLOOS release validation and preregistered ETF veto episode counts."""
import argparse
from decimal import Context, Decimal, ROUND_HALF_EVEN, localcontext
from pathlib import Path
import re
import sys

from research.campaigns.batch21_vintage_macro_signals import offline
from research.datalake.vintage_cftc import CUTOFF, calendar_date, require, utc
from research.datalake.vintage_eval_cli import check_path
from research.datalake.vintage_ingest import read
from research.factory.ledger import decode, encode

CUTOFF_TEXT = CUTOFF.strftime("%Y-%m-%dT%H:%M:%SZ")
COUNTS = {"respondents", "tightened", "eased", "stronger", "weaker"}
FIELDS = COUNTS | {"obs_date", "known_at_utc", "release_kind"}
POLICY = dict(schema="gelt.sloos.readiness.v1", cutoff_utc=CUTOFF_TEXT,
              holdout_materialized=False, tier3_locked=True, status="NOT_QUALIFIED",
              route="ROUTE_SHADOW_ONLY", evidence="SUPPLIED_UNVERIFIED")


def ratio(numerator, denominator):
    # Preserve the exact operands even when the decimal expansion repeats.
    with localcontext(Context(prec=50, rounding=ROUND_HALF_EVEN)):
        value = Decimal(numerator) / Decimal(denominator)
    return dict(decimal=format(value, "f"), numerator=str(numerator), denominator=str(denominator))


def breakeven(base_side_bps="25"):
    require(type(base_side_bps) is str and re.fullmatch(
        r"(?:0|[1-9][0-9]{0,3})(?:[.][0-9]{1,12})?", base_side_bps), "invalid fee")
    with localcontext(Context(prec=50)):
        side = 2 * Decimal(base_side_bps)
        require(side < 10000, "invalid stressed fee")
        # ((1+r)/(1-r)-1)*10000, with just one division.
        gross = ratio(20000 * side, 10000 - side)
    return dict(base_side_bps=base_side_bps, multiple=2, stressed_side_bps=format(side, "f"),
                gross_breakeven_bps=gross)


def releases(bundle):
    require(type(bundle) is dict and bundle.keys() == {
        "schema", "cutoff_utc", "holdout_materialized", "releases"}
        and bundle["schema"] == "gelt.sloos.vintage.v1"
        and bundle["holdout_materialized"] is False and bundle["cutoff_utc"] == CUTOFF_TEXT
        and type(bundle["releases"]) is list, "invalid bundle")
    previous_quarter = previous_time = None
    result = []
    for row in bundle["releases"]:
        require(type(row) is dict and row.keys() == FIELDS and row["release_kind"] == "initial",
                "original release required")
        day = calendar_date(row["obs_date"])
        known = utc(row["known_at_utc"])
        quarter = day.year, (day.month - 1) // 3
        require(day <= known.date() and (previous_quarter is None or
                (previous_quarter < quarter and previous_time < known)), "invalid release order")
        previous_quarter, previous_time = quarter, known
        require(all(type(row[k]) is int and 0 <= row[k] < 10**18 for k in COUNTS), "invalid count")
        n = row["respondents"]
        require(n > 0 and row["tightened"] + row["eased"] <= n
                and row["stronger"] + row["weaker"] <= n, "inconsistent responses")
        t = 100 * (row["tightened"] - row["eased"])
        d = 100 * (row["stronger"] - row["weaker"])
        # Compare before division so no rounding can change either strict boundary.
        result.append((known, dict(obs_date=row["obs_date"], known_at_utc=row["known_at_utc"],
                                   T=ratio(t, n), D=ratio(d, n), veto=t > 5*n and d < -5*n)))
    return result


def evaluate(bundle, *, as_of_utc=None, base_side_bps="25"):
    """Validate every release before restricting the point-in-time view."""
    end = CUTOFF if as_of_utc is None else utc(as_of_utc)
    readings, starts = [], []
    for known, reading in releases(bundle):
        if known >= end:
            break
        # Only a published non-veto separates episodes. Gaps are not resets.
        if reading["veto"] and (not readings or not readings[-1]["veto"]):
            starts.append(reading["known_at_utc"])
        readings.append(reading)
    in_2022 = any(stamp.startswith("2022-") for stamp in starts)
    return dict(**POLICY, as_of_exclusive_utc=as_of_utc or CUTOFF_TEXT, readings=readings,
                veto_episode_count=len(starts), episode_releases_utc=starts,
                has_2022_episode=in_2022, ready_for_preregistered_screen=len(starts) >= 3 and in_2022,
                fees=breakeven(base_side_bps))


def load(path, *, as_of_utc=None, base_side_bps="25"):
    path = Path(path).absolute()
    check_path(path)
    return evaluate(decode(read(path, 1 << 20)), as_of_utc=as_of_utc, base_side_bps=base_side_bps)


class Once(argparse.Action):
    def __call__(self, parser, namespace, value, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("duplicate argument")
        setattr(namespace, self.dest, value)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--input", required=True, action=Once, help="local normalized SLOOS JSON")
    parser.add_argument("--as-of-utc", action=Once, help="optional exclusive pre-cutoff decision instant")
    parser.add_argument("--base-side-bps", action=Once, help="base fee per side before 2x stress (default 25)")
    args = parser.parse_args(argv)
    try:
        base = "25" if args.base_side_bps is None else args.base_side_bps
        report = load(args.input, as_of_utc=args.as_of_utc, base_side_bps=base)
    except (OSError, ValueError, TypeError, ArithmeticError, RecursionError):
        sys.stdout.buffer.write(encode(dict(**POLICY, ready_for_preregistered_screen=False,
                                            error="INVALID_INPUT")))
        return 1
    sys.stdout.buffer.write(encode(report))
    return 0


if __name__ == "__main__":
    sys.addaudithook(offline)
    sys.exit(main())
