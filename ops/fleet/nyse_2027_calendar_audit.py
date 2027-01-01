"""Synthetic 2027 NYSE core sessions and daily UTC crypto shadow receipts.

With no arguments, rehearse the year. For a snapshot pass five literals:
AT ETF OPTIONS BTC ETH. AT is an ET calendar date (noon) or an offset
timestamp. Each core book is open or closed. BTC and ETH are UTC midnight
receipts. No files are accepted.
"""
from datetime import date, datetime, time, timedelta, timezone
import json
import re
import sys
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError


UTC = timezone.utc
# https://www.nyse.com/trade/hours-calendars
# Shared core session only. Eligible option classes can trade until 13:15
# on November 26 and are outside this synthetic 13:00 ET contract.
HOLIDAYS = {
    "2027-01-01", "2027-01-18", "2027-02-15", "2027-03-26", "2027-05-31",
    "2027-06-18", "2027-07-05", "2027-09-06", "2027-11-25", "2027-12-24",
}
EARLY_CLOSE = "2027-11-26"
DAY = r"[0-9]{4}-[0-9]{2}-[0-9]{2}"
# Some ISO parsers normalize 24:00 into the following receipt day.
HOUR = r"(?:[01][0-9]|2[0-3])"
STAMP = (DAY + "T" + HOUR + r":[0-5][0-9]:[0-5][0-9](?:\.[0-9]{1,6})?"
         + r"(?:Z|[+-]" + HOUR + r":[0-5][0-9])")


def new_york():
    """Fail closed if the local IANA database is absent or lacks 2027 DST."""
    try:
        zone = ZoneInfo("America/New_York")
    except (ZoneInfoNotFoundError, OSError, ValueError) as exc:
        raise ValueError("America/New_York unavailable") from exc
    for switch, before, after in (
        (datetime(2027, 3, 14, 7, tzinfo=UTC), -5, -4),
        (datetime(2027, 11, 7, 6, tzinfo=UTC), -4, -5),
    ):
        prior = switch - timedelta(microseconds=1)
        if (prior.astimezone(zone).utcoffset() != timedelta(hours=before)
                or switch.astimezone(zone).utcoffset() != timedelta(hours=after)):
            raise ValueError("unexpected America/New_York transitions")
    return zone


def instant(at, zone):
    if re.fullmatch(DAY, at):
        return datetime.combine(date.fromisoformat(at), time(12), zone).astimezone(UTC)
    if not re.fullmatch(STAMP, at) or at.endswith("-00:00"):
        raise ValueError("expected an ET date or an offset timestamp")
    return datetime.fromisoformat(at.replace("Z", "+00:00")).astimezone(UTC)


def bounds(day, zone):
    if day.year != 2027:
        raise ValueError("outside the 2027 ET calendar")
    if day.weekday() >= 5 or day.isoformat() in HOLIDAYS:
        return "closed", None, None
    early = day.isoformat() == EARLY_CLOSE
    start = datetime.combine(day, time(9, 30), zone)
    end = datetime.combine(day, time(13 if early else 16), zone)
    return "early-close" if early else "regular", start.astimezone(UTC), end.astimezone(UTC)


def stamp(dt):
    return dt.isoformat().replace("+00:00", "Z")


def audit(at, etf, options, btc, eth):
    """Check each observed book independently, including outside core hours."""
    zone = new_york()
    now = instant(at, zone)
    day = now.astimezone(zone).date()
    session, start, end = bounds(day, zone)
    expected = "open" if start is not None and start <= now < end else "closed"
    if etf != expected or options != expected:
        raise ValueError(f"both core books must be {expected}")
    # Same daily stamp as healthcheck.current_receipts, with no NYSE grace.
    due = f"{now.date()}T00:00:00Z"
    for name, receipt in (("BTC", btc), ("ETH", eth)):
        if receipt != due:
            raise ValueError(f"{name} requires the current UTC midnight receipt")
    return dict(at_utc=stamp(now), date_et=str(day), session=session,
                open_utc=stamp(start) if start else None, close_utc=stamp(end) if end else None,
                etf=etf, options=options, btc=btc, eth=eth)


def rehearsal():
    """Exercise a daytime snapshot every day and both edges of each session."""
    zone = new_york()
    counts = {"regular": 0, "closed": 0, "early-close": 0}
    checks = 0
    tick = timedelta(microseconds=1)
    for offset in range(365):
        day = date(2027, 1, 1) + timedelta(days=offset)
        session, start, end = bounds(day, zone)
        counts[session] += 1
        due = f"{day}T00:00:00Z"
        state = "closed" if start is None else "open"
        audit(str(day), state, state, due, due)
        checks += 1
        if start is not None:
            for at, state in ((start - tick, "closed"), (start, "open"),
                              (end - tick, "open"), (end, "closed")):
                audit(stamp(at), state, state, due, due)
                checks += 1
    return dict(days=counts, checks=checks, year=2027)


def main(args):
    if args in (["-h"], ["--help"]):
        print(__doc__)
        return 0
    if len(args) not in (0, 5) or any("sealed-holdout-" in arg.lower() for arg in args):
        print("expected no arguments or five synthetic literals (see --help)", file=sys.stderr)
        return 1
    try:
        result = audit(*args) if args else rehearsal()
    except (ValueError, OverflowError) as exc:
        print(f"calendar audit refused: {exc}", file=sys.stderr)
        return 1
    print(json.dumps(dict(synthetic=True, tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                          scope="NYSE core session", **result), sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
