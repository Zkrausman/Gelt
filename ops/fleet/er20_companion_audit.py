"""Compare one frozen ER20 forward trio. No tape replay or host health probes."""
import argparse
from contextlib import contextmanager
from datetime import date, timedelta
from fractions import Fraction
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import sys


# Support -IS without putting a caller-controlled directory on sys.path.
if __package__:
    from . import healthcheck as health
else:
    sys.dont_write_bytecode = True
    spec = importlib.util.spec_from_file_location("healthcheck", Path(__file__).resolve().with_name("healthcheck.py"))
    health = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(health)

MODES = ("fixed", "invvol")
ER_NAMES = ("barbell.er20.cappedcore.forward.json", "barbell.er20.cappedcore.invvol.forward.json")
FLOOR = "0.000207247"
STOP = "425.00"
LIMIT = 512 << 10


def require(ok):
    if not ok:
        raise ValueError("invalid frozen comparison")


def entry(fd, name):
    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
    require(info.st_mode == stat.S_IFREG | 0o600 and info.st_uid == os.geteuid()
            and info.st_nlink == 1 and 0 < info.st_size <= LIMIT)
    return info


@contextmanager
def frozen(folder, names):
    """Pin all three before reading any. Verify again after parsing and arithmetic."""
    require(folder.is_absolute() and all(".env" not in s.lower() and "holdout" not in s.lower()
                                         and s != ".git" for s in folder.parts))
    with health.publication_directory(folder) as fd:
        directory = os.fstat(fd)
        require(directory.st_mode == stat.S_IFDIR | 0o700 and directory.st_uid == os.geteuid())
        original = {name: entry(fd, name) for name in names}
        data = [health.bounded(Path(name), LIMIT, dir_fd=fd, expected=info)
                for name, info in original.items()]
        yield data
        with health.publication_directory(folder) as current:
            require(health.same_publication(directory, os.fstat(current)))
            for (name, before), raw in zip(original.items(), data, strict=True):
                require(health.bounded(Path(name), LIMIT, dir_fd=current, expected=before) == raw)
            for name, before in original.items():
                require(health.same_publication(before, entry(current, name)))
            require(health.same_publication(directory, os.fstat(current)))


def decode(raw):
    def invalid(_):
        raise ValueError("non-integer JSON number")

    doc = json.loads(raw.decode("utf-8"), object_pairs_hook=health.unique,
                     parse_float=invalid, parse_constant=invalid)
    # Go's private wire is compact, field-ordered UTF-8 with no trailing LF.
    require(type(doc) is dict and json.dumps(doc, separators=(",", ":")).encode() == raw)
    return doc


def episodes(doc, er20, equity, dd):
    """Check lossless episode ratios before rounding to the displayed summary."""
    rows = doc["drawdown_episodes"]
    require(type(rows) is list)
    start, cutoff = map(health.midnight, (doc["crypto_first_date"], doc["as_of"]))
    earliest, high, worst = start, 500, Fraction(0)
    for i, row in enumerate(rows):
        require(type(row) is dict and list(row) == health.EPISODE_FIELDS)
        peak = date.fromisoformat(row["peak_date"])
        fall, duration = row["peak_to_trough_sessions"], row["duration_sessions"]
        require(type(fall) is type(duration) is int and 0 <= fall <= duration < doc["bars_processed"]
                and type(row["recovered"]) is bool and peak.isoformat() == row["peak_date"]
                and earliest <= peak < cutoff and row["trough_date"] == (peak+timedelta(days=fall)).isoformat())
        end = peak+timedelta(days=duration)
        if row["recovered"]:
            require(fall < duration and end < cutoff and row["recovery_date"] == end.isoformat())
        else:
            require(i == len(rows)-1 and row["recovery_date"] == "" and end+timedelta(days=1) == cutoff)
        h, low, depth = (health.episode_value(row[k]) for k in ("peak_equity", "trough_equity", "drawdown_pct"))
        require(h >= high and 425 < low < h and (h-low)/h == depth < Fraction(3, 20))
        if fall == 0:
            # ER20 alone can pay the entry fee on bucket zero with ETF pre-roll.
            prior = (start-health.midnight(doc["etf_first_date"])).days
            require(er20 and i == 0 and peak == start and health.session(start) and h == 500
                    and sum(health.session(start-timedelta(days=j)) for j in range(1, prior+1)) >= 121
                    and low == 275+225/Fraction("1.0005"))
        if fall == duration:
            require((low*100+Fraction(1, 2)) // 1 == equity*100)
        earliest, high, worst = end, h, max(worst, depth)
    require((worst*100_000_000+Fraction(1, 2)) // 1 == dd*1_000_000)
    if not rows or rows[-1]["recovered"]:
        require(equity+Fraction("0.005") > high)
    else:
        require(low < equity+Fraction("0.005") and equity-Fraction("0.005") < high)


def companion(raw, doc, mode, reference, er20):
    fields = health.BARBELL_FIELDS + ["drawdown_episodes"]
    if er20:
        fields += ["owner_btc_floor", "hard_stop_usd"]
        require(doc["owner_btc_floor"] == FLOOR and doc["hard_stop_usd"] == STOP)
        require(doc["strategy"] == "barbell500-er20-capped-core-"+mode)
    else:
        # Invoke the original capped reader only with the original receipt.
        health.audit.capped_receipt(raw, mode, health.unique, reference)
    require(list(doc) == fields and doc["mode"] == mode)
    shared = ("schema", "status", "route") + health.audit.GENERATION + health.audit.HISTORY
    require(all(doc[k] == reference[k] for k in shared))
    require(type(doc["bars_processed"]) is type(doc["etf_bars_processed"]) is int)
    require(doc["etf_held"] in ("", "GLD", "QQQ", "SMH", "TLT", "XLE")
            and doc["crypto_held"] in ("", "BTC/USD", "ETH/USD"))
    etf, crypto = (health.wire_number(doc[k], 2) for k in ("etf_cap", "crypto_cap"))
    require(doc["reserve_cash"] == "50.00" and 150 <= etf <= 225 and 150 <= crypto <= 300)
    if mode == "fixed":
        require(etf == crypto == 225)
    else:
        require(etf+crypto == 450 or etf == 225 and crypto < 225)
    # V1 already verified the common calendar. Capped books may enter on
    # 121 prior ETF closes even during the first 55 crypto buckets.
    last = health.midnight(doc["as_of"])-timedelta(days=1)
    etf_ready = doc["etf_bars_processed"] >= 122
    crypto_ready = doc["bars_processed"] >= 57 and doc["etf_bars_processed"]-int(health.session(last)) >= 60
    require((not doc["etf_held"] or etf_ready) and (not doc["crypto_held"] or crypto_ready))
    if not (etf_ready or crypto_ready):
        require(doc["equity"] == "500.00" and not doc["drawdown_episodes"] and etf == crypto == 225)


def delta(left, right):
    # Integer cents avoid both binary floats and the ambient Decimal precision.
    cents = int((health.wire_number(left, 2)-health.wire_number(right, 2))*100)
    whole, fraction = divmod(abs(cents), 100)
    return ("-" if cents < 0 else "") + f"{whole}.{fraction:02d}"


def audit(folder, mode, as_of):
    index = MODES.index(mode)
    health.midnight(as_of)
    names = (health.BARBELL_NAMES[index], health.audit.CAPPED_NAMES[index], ER_NAMES[index])
    with frozen(folder, names) as raw:
        v1, capped, er = map(decode, raw)
        health.barbell_document(raw[0], mode)
        companion(raw[1], capped, mode, v1, False)
        companion(raw[2], er, mode, v1, True)
        for doc in (v1, capped, er):
            equity = health.wire_number(doc["equity"], 2)
            require(doc["as_of"] == as_of and doc["tier3_locked"] is True and doc["state"] == "active"
                    and type(doc["breaker_trips"]) is int and doc["breaker_trips"] == 0
                    and equity > 425)
            if "drawdown_episodes" in doc:
                episodes(doc, doc is er, equity, health.wire_number(doc["max_dd_pct"], 6))
        return dict(schema="gelt.barbell.er20_companion_audit.v1", verdict="ALIGNED",
                    mode=mode, as_of=as_of, route=v1["route"], status=v1["status"], tier3_locked=True,
                    er20_policy=dict(owner_btc_floor=er["owner_btc_floor"], hard_stop_usd=er["hard_stop_usd"]),
                    etf_tape_sha256=v1["etf_tape_sha256"], crypto_tape_sha256=v1["crypto_tape_sha256"],
                    receipt_sha256={name: hashlib.sha256(data).hexdigest() for name, data in zip(names, raw)},
                    equity_usd=dict(v1=v1["equity"], lowvol_capped_core=capped["equity"], er20=er["equity"]),
                    er20_minus_v1_usd=delta(er["equity"], v1["equity"]),
                    er20_minus_lowvol_capped_core_usd=delta(er["equity"], capped["equity"]))


class Once(argparse.Action):
    def __call__(self, parser, namespace, values, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("each input must be supplied exactly once")
        setattr(namespace, self.dest, values)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--forward-dir", type=Path, required=True, action=Once)
    parser.add_argument("--mode", choices=MODES, required=True, action=Once)
    parser.add_argument("--as-of", required=True, action=Once, help="exclusive UTC midnight YYYY-MM-DDT00:00:00Z")
    args = parser.parse_args(argv)
    try:
        report = audit(args.forward_dir, args.mode, args.as_of)
    except health.INPUT_ERRORS + (ArithmeticError, AttributeError):
        print("ER20 companion audit refused", file=sys.stderr)
        return 1
    print(json.dumps(report, sort_keys=True, separators=(",", ":")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
