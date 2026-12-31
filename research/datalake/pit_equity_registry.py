"""Offline forward watchlists and point-in-time single-stock eligibility."""
from contextlib import ExitStack
from datetime import date, datetime, timedelta, timezone
import json
import os
from pathlib import Path
import re
import sys

from research.datalake import gics_etf_universe as gate


FORWARD = "forward_shadow_only"
HISTORICAL = "historical_backtest"
INVALID = "INVALID_REGISTRY"
COMMON = {"mode", "historical_backtest_allowed", "tier3_locked", "as_of_utc"}
TICKER = re.compile(r"[A-Z]{1,5}(?:[.-][A-Z])?")
DAY = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")
STAMP = re.compile(DAY.pattern + r"T(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]{1,6})?Z")
EPOCH = datetime(1970, 1, 1, tzinfo=timezone.utc)
CUTOFF = EPOCH + timedelta(seconds=gate.CUTOFF)


def _require(ok):
    if not ok:
        raise ValueError(INVALID)


def _ticker(value):
    return type(value) is str and TICKER.fullmatch(value)


def _utc(value):
    _require(type(value) is str and STAMP.fullmatch(value))
    return datetime.fromisoformat(value[:-1] + "+00:00")


def _midnight(value):
    _require(type(value) is str and DAY.fullmatch(value))
    day = date.fromisoformat(value)
    _require(EPOCH.date() < day < CUTOFF.date())
    return datetime.combine(day, datetime.min.time(), tzinfo=timezone.utc)


def _watchlist(m):
    _require(m.keys() == COMMON | {"watchlist"} and m["mode"] == FORWARD
             and m["tier3_locked"] is True and m["historical_backtest_allowed"] is False
             and type(m["watchlist"]) is list and m["watchlist"])
    as_of = _utc(m["as_of_utc"])
    seen = set()
    fractional = 0
    for row in m["watchlist"]:
        _require(type(row) is dict and row.keys() == {
            "symbol", "enrolled_at", "fractional_eligible", "liquid_us_equity"}
            and _ticker(row["symbol"]) and row["symbol"] not in seen
            and row["liquid_us_equity"] is True and type(row["fractional_eligible"]) is bool
            and _utc(row["enrolled_at"]) <= as_of)
        seen.add(row["symbol"])
        fractional += row["fractional_eligible"]
    return dict(mode=FORWARD, symbols=len(seen), fractional_eligible=fractional,
                tier3_locked=True, historical_backtest_allowed=False)


def _interval(span, as_of):
    _require(type(span) is dict and span.keys() == {
        "symbol", "index", "effective_from", "effective_to", "known_at_utc"})
    left = _midnight(span["effective_from"])
    right = _midnight(span["effective_to"])
    known = _utc(span["known_at_utc"])
    # Preserve microseconds through the causal comparison. Round availability
    # up to the next whole second only for the FLEET-912 integer interface.
    _require(EPOCH < known <= left <= right <= as_of)
    return dict(symbol=span["symbol"], index=span["index"],
                effective_from=(left - EPOCH).days * 86400,
                effective_to=((right - EPOCH).days + 1) * 86400,
                known_at=(known - EPOCH) // timedelta(seconds=1) + bool(known.microsecond))


def _historical(m):
    _require(m.keys() == COMMON | {"symbol", "index", "start", "end", "membership_intervals",
                                  "delisted_tickers_covered", "delisting_return_policy"}
             and m["mode"] == HISTORICAL and m["tier3_locked"] is True
             and m["historical_backtest_allowed"] is True and m["delisted_tickers_covered"] is True
             and _ticker(m["symbol"]) and type(m["membership_intervals"]) is list)
    as_of = _utc(m["as_of_utc"])
    start, end = _midnight(m["start"]), _midnight(m["end"])
    _require(start <= end <= as_of < CUTOFF)
    # Both the window and each interval use inclusive UTC dates here.
    # FLEET-912 checks the ordered half-open chain, identities and policy.
    proof = gate.validate_single_stock_manifest(dict(
        mode=HISTORICAL, symbol=m["symbol"], index=m["index"],
        start=(start - EPOCH).days * 86400, end=((end - EPOCH).days + 1) * 86400,
        membership_intervals=[_interval(span, as_of) for span in m["membership_intervals"]],
        delisting_return_policy=m["delisting_return_policy"]))
    return dict(proof, mode=HISTORICAL, intervals=len(m["membership_intervals"]))


def validate_manifest(manifest):
    """Accept exactly one watchlist or single-name ledger. Never infer a grant."""
    _require(type(manifest) is dict)
    if manifest.get("mode") == HISTORICAL or manifest.get("historical_backtest_allowed") is True:
        try:
            return _historical(manifest)
        except ValueError:
            raise gate.SurvivorshipUnproven(gate.UNPROVEN) from None
    return _watchlist(manifest)


def check(path):
    """Pin each parent by descriptor and use the bounded FLEET-912 JSON reader."""
    parts = Path(path).absolute().parts
    _require(len(parts) > 1 and ".." not in parts and not any(
        "sealed-holdout" in part.casefold() or part == "gelt-datalake" for part in parts))
    with ExitStack() as stack:
        directory = None
        for part in parts[:-1]:
            directory = os.open(part, os.O_RDONLY | os.O_NOFOLLOW | os.O_DIRECTORY, dir_fd=directory)
            stack.callback(os.close, directory)
        return validate_manifest(gate._read(directory, parts[-1]))


def main(argv=None):
    args = sys.argv[1:] if argv is None else argv
    try:
        _require(len(args) == 3 and args[:2] == ["check", "--manifest"] and args[2])
        result = check(args[2])
    except (ValueError, OSError, RecursionError) as exc:
        code = gate.UNPROVEN if isinstance(exc, gate.SurvivorshipUnproven) else INVALID
        print(json.dumps(dict(error=code, tier3_locked=True, historical_backtest_allowed=False)))
        return 2
    print(json.dumps(result, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
