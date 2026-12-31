"""Read-only Train+Val ETF validation and single-stock survivorship gate."""
from contextlib import ExitStack
from datetime import datetime, timezone
from decimal import Decimal
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys


CUTOFF = 1757548800
SESSIONS = 1288
UNIVERSES = {
    "gelt.tbill-etf-train-val.v1": ["BIL", "SGOV"],
    "gelt.gics11-etf-train-val.v1": [
        "BIL", "GLD", "IEF", "SPY", "TLT", "XLB", "XLC", "XLE",
        "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY",
    ],
}
STOCK = "gelt.single-stock.v1"
UNPROVEN = "SURVIVORSHIP_BIAS_UNPROVEN"
INVALID = "INVALID_DATASET"
PIN = re.compile(r"[a-f0-9]{64}")
PRICE = re.compile(r"[0-9]{1,18}(?:\.[0-9]{1,18})?")
IDENTIFIER = re.compile(r"[A-Z][A-Z0-9.-]{0,31}")


class SurvivorshipUnproven(ValueError):
    """The supplied evidence cannot authorize a historical backtest."""


def _require(condition):
    if not condition:
        raise ValueError(INVALID)


def _day(value):
    return type(value) is int and 0 < value <= CUTOFF and value % 86400 == 0


def _utc(ts):
    return datetime.fromtimestamp(ts, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _identifier(value):
    return type(value) is str and IDENTIFIER.fullmatch(value)


def validate_single_stock_manifest(manifest):
    """Return historical permission only for a complete, causal membership chain."""
    def prove(condition):
        if not condition:
            raise SurvivorshipUnproven(UNPROVEN)

    m = manifest
    prove(type(m) is dict and m.get("schema", STOCK) == STOCK)
    base = {"schema", "mode", "symbol", "historical_backtest_allowed"}
    if m.get("mode") == "forward_shadow_only":
        prove(m.keys() <= base and m.get("historical_backtest_allowed", False) is False
              and ("symbol" not in m or _identifier(m["symbol"])))
        return dict(tier3_locked=True, historical_backtest_allowed=False)

    prove(m.get("mode") == "historical_backtest"
          and m.get("historical_backtest_allowed", True) is True
          and m.keys() <= base | {"index", "start", "end", "membership_intervals",
                                  "delisting_return_policy"}
          and _identifier(m.get("symbol")) and _identifier(m.get("index"))
          and m.get("delisting_return_policy") == "require_delisting_return")
    start, end = m.get("start"), m.get("end")
    intervals = m.get("membership_intervals")
    prove(_day(start) and _day(end) and start < end and type(intervals) is list and intervals)
    # Half-open spans must join exactly. No sorting, gap filling or hindsight.
    cursor = start
    for i, span in enumerate(intervals):
        prove(type(span) is dict and span.keys() == {
            "symbol", "index", "known_at", "effective_from", "effective_to"}
            and span["symbol"] == m["symbol"] and span["index"] == m["index"])
        left, right, known = span["effective_from"], span["effective_to"], span["known_at"]
        prove(_day(left) and _day(right) and type(known) is int and 0 < known <= left
              and (left <= start if i == 0 else left == cursor) and cursor < right
              and cursor < end)
        cursor = right
    prove(cursor >= end)
    return dict(tier3_locked=True, historical_backtest_allowed=True)


def _canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def _unique(pairs):
    obj = dict(pairs)
    _require(len(obj) == len(pairs))
    return obj


def _reject_number(_):
    # Only integer epochs/counts and string prices are in the wire contract.
    raise ValueError(INVALID)


def _read(directory, name, pin=None):
    fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(fd)
        _require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and 0 < info.st_size <= 1 << 20)
        raw = stream.read(info.st_size + 1)
        _require(len(raw) == info.st_size)
    if pin is not None:
        _require(hashlib.sha256(raw).hexdigest() == pin)
    obj = json.loads(raw.decode("utf-8"), object_pairs_hook=_unique,
                     parse_float=_reject_number, parse_constant=_reject_number)
    _require(type(obj) is dict)
    if pin is not None:
        _require(raw == _canonical(obj))
    return obj


def _header(m):
    fields = {"schema", "symbols", "sessions", "total_common_sessions", "end",
              "holdout_materialized", "timeframe", "provenance", "trainval"}
    optional = {"venue", "start", "trainval_sessions", "calendar_sha256", "start_utc",
                "end_exclusive_utc", "validation", "validation_utc", "holdout_end"}
    _require(fields <= m.keys() <= fields | optional
             and m.get("venue", "alpaca-etf") == "alpaca-etf"
             and type(m["schema"]) is str and m["schema"] in UNIVERSES
             and m["symbols"] == UNIVERSES[m["schema"]]
             and type(m["end"]) is int and m["end"] == CUTOFF
             and m["holdout_materialized"] is False and m["timeframe"] == "1d")
    sessions = m["sessions"]
    _require(type(sessions) is list and len(sessions) == SESSIONS
             and type(m["total_common_sessions"]) is int and m["total_common_sessions"] == SESSIONS
             and type(m.get("trainval_sessions", SESSIONS)) is int
             and m.get("trainval_sessions", SESSIONS) == SESSIONS
             and all(_day(t) and t < CUTOFF for t in sessions)
             and sessions == sorted(set(sessions)) and m.get("start", sessions[0]) == sessions[0])
    if "calendar_sha256" in m:
        _require(type(m["calendar_sha256"]) is str and PIN.fullmatch(m["calendar_sha256"]))
    if "start_utc" in m:
        _require(type(m["start_utc"]) is str and m["start_utc"] == _utc(sessions[0]))
    if "end_exclusive_utc" in m:
        _require(type(m["end_exclusive_utc"]) is str and m["end_exclusive_utc"] == _utc(CUTOFF))
    if "validation" in m:
        _require(_day(m["validation"]) and sessions[0] < m["validation"] < CUTOFF)
    if "validation_utc" in m:
        _require("validation" in m and type(m["validation_utc"]) is str
                 and m["validation_utc"] == _utc(m["validation"]))
    if "holdout_end" in m:
        _require(type(m["holdout_end"]) is int and m["holdout_end"] > CUTOFF
                 and m["holdout_end"] % 86400 == 0)
    origin = m["provenance"]
    expected = {"feed", "adjustment", "timeframe", "splits", "dividends", "total_return"}
    _require(type(origin) is dict and expected <= origin.keys() <= expected | {"source"}
             and origin.get("source", "alpaca:stocks") == "alpaca:stocks"
             and origin["feed"] in ("iex", "sip") and origin["timeframe"] == "1d"
             and origin["adjustment"] == "all"
             and all(origin[k] is True for k in ("splits", "dividends", "total_return")))
    pins = m["trainval"]
    _require(type(pins) is dict and pins.keys() == set(m["symbols"])
             and all(type(p) is str and PIN.fullmatch(p) for p in pins.values())
             and len(set(pins.values())) == len(pins))


def _series(obj, symbol, m):
    fields = {"symbol", "provenance", "bars"}
    _require(fields <= obj.keys() <= fields | {"venue"} and obj["symbol"] == symbol
             and obj.get("venue", "alpaca-etf") == "alpaca-etf"
             and _canonical(obj["provenance"]) == _canonical(m["provenance"])
             and type(obj["bars"]) is list and len(obj["bars"]) == SESSIONS)
    prices = {"ts", "o", "h", "l", "c"}
    for bar, ts in zip(obj["bars"], m["sessions"], strict=True):
        _require(type(bar) is dict and bar.keys() <= prices | {"v"} and prices <= bar.keys()
                 and type(bar["ts"]) is int and bar["ts"] == ts
                 and all(type(bar[k]) is str and PRICE.fullmatch(bar[k])
                         for k in bar if k != "ts"))
        o, high, low, close = (Decimal(bar[k]) for k in "ohlc")
        _require(0 < low <= min(o, close) <= max(o, close) <= high)


def validate_directory(path):
    """Validate the entire inventory under one directory descriptor on Linux."""
    with ExitStack() as stack:
        parts = Path(path).absolute().parts
        _require(".." not in parts)
        directory = None
        for part in parts:
            directory = os.open(part, os.O_DIRECTORY | os.O_RDONLY | os.O_NOFOLLOW,
                                dir_fd=directory)
            stack.callback(os.close, directory)
        envelope = _read(directory, "manifest.json")
        _require(envelope.keys() == {"manifest", "sha256"})
        m = envelope["manifest"]
        _require(type(m) is dict and hashlib.sha256(_canonical(m)).hexdigest() == envelope["sha256"])
        if m.get("schema") == STOCK:
            _require(os.listdir(directory) == ["manifest.json"])
            return validate_single_stock_manifest(m)
        _header(m)
        pins = m["trainval"]
        _require(set(os.listdir(directory)) == {"manifest.json"} | {p + ".json" for p in pins.values()})
        for symbol, pin in pins.items():
            _series(_read(directory, pin + ".json", pin), symbol, m)
        return dict(tier3_locked=True, schema=m["schema"], feed=m["provenance"]["feed"],
                    total_common_sessions=SESSIONS, symbols=len(pins), holdout_materialized=False)


def main(argv=None):
    args = sys.argv[1:] if argv is None else argv
    try:
        _require(len(args) == 3 and args[:2] == ["validate", "--dir"] and args[2])
        result = validate_directory(args[2])
    except (ValueError, OSError, RecursionError) as error:
        code = UNPROVEN if isinstance(error, SurvivorshipUnproven) else INVALID
        print(json.dumps(dict(error=code, tier3_locked=True)))
        return 2
    print(json.dumps(result, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
