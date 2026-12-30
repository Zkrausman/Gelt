#!/usr/bin/env python3
"""Audit private synthetic indicative option snapshots against closed NYSE sessions."""
import argparse
from datetime import date, datetime, timedelta, timezone
from decimal import Decimal
from fractions import Fraction
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import sys

# Use only the existing no-follow evidence reader, calendar and timestamp
# parsers. Do not run a health probe or discover a host snapshot directory.
if __package__:
    from ops.fleet import stage2_readiness as stage
else:
    sys.dont_write_bytecode = True
    source = Path(__file__).parents[2] / "ops/fleet/stage2_readiness.py"
    spec = importlib.util.spec_from_file_location("stage2_readiness", source)
    stage = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(stage)

ROOTS = ("SPY", "QQQ", "IBIT")
BANDS = ("14-21", "22-35", "36-45")
DAY = timedelta(days=1)
# NYSE-2025-2027-v1, internal/etfshadow/calendar.go.
EARLY = {"2025-07-03", "2025-11-28", "2025-12-24", "2026-11-27", "2026-12-24", "2027-11-26"}
LOCKS = dict(tier3_locked=True, options_live_unlock_usd="2500.00", activation=False,
             route="ROUTE_SHADOW_ONLY", status="NOT_QUALIFIED")


def require(ok):
    if not ok:
        raise ValueError("invalid audit input")


def parse_date(text):
    day = date.fromisoformat(text)
    require(day.isoformat() == text)
    return day


def hours(day):
    if not stage.audit.session_day(day):
        return None
    # Second Sunday of March through the first Sunday of November.
    march, november = date(day.year, 3, 8), date(day.year, 11, 1)
    summer = march + (6 - march.weekday()) * DAY <= day < november + (6 - november.weekday()) * DAY
    shift = 4 if summer else 5
    midnight = datetime(day.year, day.month, day.day, tzinfo=timezone.utc)
    close = 13 if day.isoformat() in EARLY else 16
    return midnight + timedelta(hours=9 + shift, minutes=30), midnight + timedelta(hours=close + shift)


def required_session(as_of):
    day = as_of.date()
    while True:
        # A weekend just beyond the pinned calendar can still be served
        # by its final Friday. Never guess the schedule of an unpinned weekday.
        bounds = hours(day) if day.weekday() < 5 else None
        if bounds and bounds[1] <= as_of:
            return day
        day -= DAY


def local(path):
    path = stage.safe(path)
    require(path.name and path.anchor == "/")
    for part in path.parts:
        name = part.casefold()
        require(name not in {".config", ".ssh", ".aws", "secrets", "credentials", "gelt-shadow"})
        require("holdout" not in name and "sealed" not in name)
    for y, m, d in re.findall(r"(?<![0-9])([0-9]{4})[-_./]?([0-9]{2})[-_./]?([0-9]{2})(?![0-9])", str(path)):
        require(y + m + d < "20250911")
    return path


def inventory(files, folder):
    files.directory(folder)
    with stage.health.publication_directory(folder) as parent:
        fd = os.open(".", os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
        try:
            names = os.listdir(fd)
        finally:
            os.close(fd)
    require(len(names) <= 256 and all(re.fullmatch("[0-9a-f]{64}[.]json", n) for n in names))
    return sorted(names)


def clocks(files, path, names, now):
    if path is None:
        return {}, []
    require(path.name == "observed-at.txt")
    raw = files.read(path, 32 << 10)
    by_file, counts = {}, {}
    for line in raw.decode("ascii").removesuffix("\n").split("\n"):
        name, sep, text = line.partition("=")
        require(sep and name in names and name not in by_file)
        when = stage.audit.stamp(text)
        require(when <= now)
        by_file[name] = when
        counts[text] = counts.get(text, 0) + 1
    require(by_file.keys() == set(names))
    return by_file, [dict(timestamp=t, captures=n) for t, n in sorted(counts.items()) if n > 1]


def capture(raw, name, now, observed):
    require(hashlib.sha256(raw).hexdigest() + ".json" == name)
    doc = stage.decode(raw)
    require(list(doc) == ["utc_date", "feed", "quotes"] and doc["feed"] == "indicative")
    require(json.dumps(doc, separators=(",", ":"), allow_nan=False).encode() == raw)
    day = parse_date(doc["utc_date"])
    require(2025 <= day.year <= 2027 and day <= now[0].date())
    require(observed is None or observed[0].date() == day)
    rows = doc["quotes"]
    require(type(rows) is list and 2 <= len(rows) <= 15064)
    previous = ""
    for row in rows:
        require(list(row) == ["symbol", "bid", "ask", "timestamp"])
        symbol = row["symbol"]
        match = re.fullmatch(r"(SPY|QQQ|IBIT)([0-9]{6})[CP]([0-9]{8})", symbol)
        require(match and int(match[3]) and previous < symbol)
        previous = symbol
        dte = (date.fromisoformat("20" + match[2]) - day).days
        require(1 <= dte <= 45)
        require(all(re.fullmatch(r"[0-9]{1,16}(?:[.][0-9]{1,16})?", row[k]) for k in ("bid", "ask")))
        bid, ask = Decimal(row["bid"]), Decimal(row["ask"])
        require(bid <= ask)
        at = stage.audit.stamp(row["timestamp"])
        require(at <= (observed or now) and at[0].date() <= day)
        yield day, match[1], symbol, dte, at, bid, ask


class Coverage:
    def __init__(self):
        self.days = set()
        self.quotes = self.zero = self.duplicates = 0

    def add(self, day, bid, repeated):
        if repeated:
            self.duplicates += 1
        else:
            self.days.add(day)
            self.quotes += 1
            self.zero += int(bid == 0)

    def summary(self, days, due):
        return dict(fresh=due in self.days, latest_session=max(self.days).isoformat() if self.days else None,
                    covered_sessions=len(self.days), missing_sessions=sorted(d.isoformat() for d in days - self.days),
                    quotes=self.quotes, duplicate_timestamps=self.duplicates, zero_bids=self.zero,
                    zero_bid_ratio=str(Fraction(self.zero, self.quotes)) if self.quotes else None)


def evaluate(folder, start_date, as_of_utc, observed_at_file=None):
    now = stage.audit.stamp(as_of_utc)
    due = required_session(now[0])
    start = parse_date(start_date)
    require(date(2025, 1, 1) <= start <= due)
    sessions = {}
    for i in range((due - start).days + 1):
        day = start + i * DAY
        bounds = hours(day)
        if bounds:
            sessions[day] = bounds

    folder = local(folder)
    clock_path = local(observed_at_file) if observed_at_file is not None else None
    files = stage.Evidence()
    names = inventory(files, folder)
    observations, ties = clocks(files, clock_path, names, now)
    coverage = {root: {key: Coverage() for key in ("all", *BANDS)} for root in ROOTS}
    excluded = dict(outside_window=0, outside_session=0, stale_quote=0, below_14_dte=0)
    remaining = 128 << 20
    seen = {}
    for name in names:
        raw = files.read(folder / name, min(8 << 20, remaining))
        remaining -= len(raw)
        observed = observations.get(name)
        for day, root, symbol, dte, at, bid, ask in capture(raw, name, now, observed):
            if day < start or day > due:
                excluded["outside_window"] += 1
                continue
            if day not in sessions:
                excluded["outside_session"] += 1
                continue
            opening, closing = sessions[day]
            if at[0].date() != day or (observed and (at[0] + timedelta(minutes=15), at[1]) < observed):
                excluded["stale_quote"] += 1
                continue
            if not (opening, 0) <= at <= (closing, 0) or (observed and observed > (closing, 0)):
                excluded["outside_session"] += 1
                continue
            if dte < 14:
                excluded["below_14_dte"] += 1
                continue
            # Different contracts can legitimately share a timestamp.
            key = symbol, at
            repeated = key in seen
            require(seen.setdefault(key, (bid, ask)) == (bid, ask))
            band = BANDS[0] if dte <= 21 else BANDS[1] if dte <= 35 else BANDS[2]
            for group in ("all", band):
                coverage[root][group].add(day, bid, repeated)
    files.verify()
    days = set(sessions)
    roots = {}
    for root, groups in coverage.items():
        buckets = {band: groups[band].summary(days, due) for band in BANDS}
        roots[root] = dict(groups["all"].summary(days, due), buckets=buckets)
    return dict(schema="gelt.options.session.audit.v1", **LOCKS, calendar="NYSE-2025-2027-v1", evidence="synthetic",
                feed="indicative", as_of_utc=as_of_utc, start_date=start_date, captures=len(names),
                required_session=due.isoformat(), required_close_utc=sessions[due][1].strftime("%Y-%m-%dT%H:%M:%SZ"),
                expected_sessions=len(days), fresh=all(r["fresh"] for r in roots.values()),
                complete=all(not b["missing_sessions"] for r in roots.values() for b in r["buckets"].values()),
                clock="observed_at" if clock_path else "quote_only", duplicate_capture_timestamps=ties,
                excluded=excluded, roots=roots)


def markdown(report):
    rows = ["# Indicative options session audit", "", "Synthetic fixtures · NYSE-2025-2027-v1 · Indicative != OPRA", "",
            f"Window {report['start_date']} through {report['required_session']} · {report['expected_sessions']} sessions",
            f"Required close {report['required_close_utc']} · as of {report['as_of_utc']}",
            f"Captures {report['captures']} · clock {report['clock']} · fresh {json.dumps(report['fresh'])} "
            f"· complete {json.dumps(report['complete'])}", "",
            "| Root | DTE | Latest | Fresh | Quotes | Duplicate timestamps | Zero bids | Ratio | Missing sessions |",
            "| --- | --- | --- | --- | ---: | ---: | ---: | ---: | --- |"]
    for root in ROOTS:
        total = report["roots"][root]
        for label, row in [("14-45", total), *[(band, total["buckets"][band]) for band in BANDS]]:
            rows.append(f"| {root} | {label} | {row['latest_session'] or '—'} | {json.dumps(row['fresh'])} "
                        f"| {row['quotes']} | {row['duplicate_timestamps']} | {row['zero_bids']} "
                        f"| {row['zero_bid_ratio'] or '—'} | {', '.join(row['missing_sessions']) or '—'} |")
    rows.extend(["", "## Excluded rows", ""])
    for key, count in sorted(report["excluded"].items()):
        rows.append(f"- {key} — {count}")
    rows.extend(["", "## Duplicate capture timestamps", ""])
    for tie in report["duplicate_capture_timestamps"]:
        rows.append(f"- {tie['timestamp']} — {tie['captures']} captures")
    if not report["duplicate_capture_timestamps"]:
        rows.append("None reported." if report["clock"] == "observed_at" else "Capture clock unavailable.")
    rows.extend(["", "## Safety", ""])
    for key in LOCKS:
        rows.append(f"- `{key}: {json.dumps(report[key])}`")
    return ("\n".join(rows) + "\n").encode()


class Once(argparse.Action):
    def __call__(self, parser, namespace, value, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("duplicate flag")
        setattr(namespace, self.dest, value)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--snapshot-dir", required=True, action=Once)
    parser.add_argument("--start-date", required=True, action=Once)
    parser.add_argument("--as-of-utc", required=True, action=Once)
    parser.add_argument("--observed-at-file", action=Once)
    parser.add_argument("--format", choices=("json", "markdown"), action=Once)
    args = parser.parse_args(argv)
    try:
        report = evaluate(args.snapshot_dir, args.start_date, args.as_of_utc, args.observed_at_file)
        body = markdown(report) if args.format == "markdown" else stage.canonical(report) + b"\n"
    except stage.ERRORS:
        print("Invalid local snapshot fixtures, calendar or clock", file=sys.stderr)
        return 1
    sys.stdout.buffer.write(body)
    return 0


if __name__ == "__main__":
    sys.exit(main())
