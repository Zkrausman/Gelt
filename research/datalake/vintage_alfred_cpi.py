"""Original CPI prints only. Never infer first publication from row order."""
from dataclasses import dataclass
from datetime import date, timedelta
from fractions import Fraction

from research.datalake.vintage_cftc import calendar_date, positive_decimal, require, validate_clock

FIELDS = {"series_id", "date", "realtime_start", "value", "release_kind"}
MAX_AGE = timedelta(days=45)


def month(day):
    return day.year*12+day.month-1


@dataclass(frozen=True)
class Observation:
    realtime_start: date
    period: int
    value: Fraction
    initial: bool


@dataclass(frozen=True)
class Inflation:
    period: int
    yoy: Fraction
    prior_yoy: Fraction

    @property
    def inflation_gate(self):
        return self.yoy >= Fraction(4, 100) and self.yoy > self.prior_yoy


@dataclass(frozen=True)
class Vintages:
    observations: tuple[Observation, ...]

    def as_of(self, decision_open):
        # A release date supplies no evidence of availability at that day's open.
        today = validate_clock(decision_open).date()
        prints = {}
        latest = None
        for row in self.observations:
            if row.realtime_start >= today:
                break
            if latest is None or row.period > latest:
                latest = row.period
            if row.initial:
                prints[row.period] = row
        if latest is None or month(today)-latest > 2:
            return None
        anchors = (latest, latest-12, latest-3, latest-15)
        if any(i not in prints for i in anchors) or today-prints[latest].realtime_start > MAX_AGE:
            return None

        def yoy(i):
            return prints[i].value/prints[i-12].value-1

        return Inflation(latest, yoy(latest), yoy(latest-3))


def parse(rows):
    observations = []
    seen, originals = set(), set()
    for row in rows:
        require(type(row) is dict and row.keys() == FIELDS and row["series_id"] == "CPIAUCNS",
                "CPI vintage schema")
        day = calendar_date(row["date"])
        release = calendar_date(row["realtime_start"])
        value = positive_decimal(row["value"])
        kind = row["release_kind"]
        require(day.day == 1 and month(release) > month(day) and kind in ("initial", "revision"),
                "period or vintage type")
        key = (day, release)
        require(key not in seen, "duplicate vintage")
        seen.add(key)
        if kind == "initial":
            # Monthly first prints must have explicit provenance. An old
            # observation arriving in a later revision cannot fill a hole.
            require(day not in originals and month(release) == month(day)+1, "first print")
            originals.add(day)
        observations.append(Observation(release, month(day), value, kind == "initial"))
    observations.sort(key=lambda r: (r.realtime_start, r.period))
    revised = set()
    for row in observations:
        if row.initial:
            require(row.period not in revised, "revision before first print")
        else:
            revised.add(row.period)
    return Vintages(tuple(observations))
