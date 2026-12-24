"""Pure decoder for normalized, original BTC leveraged-money releases."""
from bisect import bisect_left
from dataclasses import dataclass
from datetime import date, datetime, timedelta, timezone
from fractions import Fraction
import re

CUTOFF = datetime(2025, 9, 11, tzinfo=timezone.utc)
MAX_AGE = timedelta(days=10)
FIELDS = {"market", "trader_class", "release_kind", "report_date", "published_utc",
          "long", "short", "open_interest"}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def calendar_date(value):
    require(type(value) is str and re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}", value), "date")
    day = date.fromisoformat(value)
    require(day < CUTOFF.date(), "cutoff")
    return day


def validate_clock(instant):
    require(type(instant) is datetime and instant.tzinfo is timezone.utc and instant < CUTOFF,
            "UTC clock or cutoff")
    return instant


def utc(value):
    # Refuse implicit midnight, offsets and sub-microsecond truncation.
    require(type(value) is str and re.fullmatch(
        r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,6})?Z", value),
        "UTC timestamp")
    return validate_clock(datetime.fromisoformat(value[:-1]+"+00:00"))


def positive_decimal(value):
    require(type(value) is str and re.fullmatch(
        r"(?:0|[1-9][0-9]{0,15})(?:\.[0-9]{1,16})?", value), "decimal string")
    number = Fraction(value)
    require(number > 0, "positive value")
    return number


def contracts(value):
    require(type(value) in (int, str) and re.fullmatch(r"0|[1-9][0-9]{0,17}", str(value)),
            "contract count")
    return int(value)


@dataclass(frozen=True)
class Release:
    published_utc: datetime
    report_date: date
    net_share: Fraction


@dataclass(frozen=True)
class Positioning:
    releases: tuple[Release, ...]

    def delta(self, decision_open):
        """Use the last two actual publications strictly before the open."""
        t = validate_clock(decision_open)
        i = bisect_left(self.releases, t, key=lambda row: row.published_utc)
        if i < 2:
            return None
        prior, latest = self.releases[i-2:i]
        if (t-latest.published_utc > MAX_AGE or
                latest.report_date-prior.report_date != timedelta(days=7) or
                t.date()-latest.report_date > timedelta(days=14) or
                any(r.published_utc.date()-r.report_date > timedelta(days=7)
                    for r in (prior, latest))):
            return None
        return latest.net_share-prior.net_share


def parse(rows):
    releases = []
    reports, times = set(), set()
    for row in rows:
        require(type(row) is dict and row.keys() == FIELDS and row["market"] == "BTC"
                and row["trader_class"] == "leveraged_money" and row["release_kind"] == "initial",
                "BTC leveraged-money schema")
        report = calendar_date(row["report_date"])
        published = utc(row["published_utc"])
        require(report < published.date() and report not in reports and published not in times,
                "ambiguous publication")
        long, short, oi = (contracts(row[k]) for k in ("long", "short", "open_interest"))
        require(oi > 0 and max(long, short) <= oi, "open interest")
        releases.append(Release(published, report, Fraction(long-short, oi)))
        reports.add(report)
        times.add(published)
    return Positioning(tuple(sorted(releases, key=lambda r: r.published_utc)))
