"""Keep only independently corroborated CPIAUCNS first prints."""
from research.datalake import vintage_alfred_cpi as cpi
from research.datalake.cftc_tff_adapter import table
from research.datalake.vintage_cftc import calendar_date, positive_decimal, require
from research.factory.ledger import decode

FIELDS = {"observation_date", "realtime_start", "value"}


def observations(raw):
    if raw.startswith(b"\xef\xbb\xbf"):
        raw = raw[3:]
    if raw.lstrip().startswith((b"[", b"{")):
        rows = decode(raw)
        if type(rows) is dict:
            require(rows.keys() == {"series_id", "observations"} and rows["series_id"] == "CPIAUCNS",
                    "ALFRED series")
            rows = rows["observations"]
        require(type(rows) is list, "ALFRED array")
        yield from rows
    else:
        yield from table(raw)


def observation(row):
    require(type(row) is dict and row.keys() - {"series_id"} == FIELDS
            and row.get("series_id", "CPIAUCNS") == "CPIAUCNS", "CPIAUCNS columns")
    period = calendar_date(row["observation_date"])
    day = calendar_date(row["realtime_start"])
    require(period.day == 1 and cpi.month(day) > cpi.month(period), "invalid vintage date")
    return period, day, positive_decimal(row["value"])


def originals(ledger):
    """An observed minimum alone cannot distinguish a truncated revision history."""
    require(type(ledger) is dict and ledger.keys() == {
        "series_id", "first_month", "last_month", "first_prints"}
        and ledger["series_id"] == "CPIAUCNS", "first-print ledger")
    first = calendar_date(ledger["first_month"])
    last = calendar_date(ledger["last_month"])
    prints = ledger["first_prints"]
    require(first.day == last.day == 1 and first <= last and type(prints) is list
            and len(prints) == cpi.month(last)-cpi.month(first)+1, "incomplete monthly ledger")
    expected = {}
    for row in prints:
        period, day, value = observation(row)
        require(first <= period <= last and period not in expected
                and cpi.month(day) == cpi.month(period)+1, "first-print provenance")
        expected[period] = (day, value)
    return expected


def normalize(raw, ledger):
    expected = originals(ledger)
    earliest, intervals = {}, {}
    for row in observations(raw):
        require(type(row) is dict, "vintage row")
        fields = row.copy()
        end = calendar_date(fields.pop("realtime_end")) if "realtime_end" in fields else None
        period, day, value = observation(fields)
        history = intervals.setdefault(period, {})
        require(period in expected and day not in history, "unknown or ambiguous vintage")
        require(end is None or day <= end, "invalid vintage interval")
        history[day] = end
        if period not in earliest or day < earliest[period][0]:
            earliest[period] = (day, value, row["value"])
    require(earliest.keys() == expected.keys(), "missing CPI period")
    result = []
    for period, (day, value, text) in sorted(earliest.items()):
        # ALFRED validity ends are inclusive. Never use them as release dates.
        history = intervals[period]
        starts = sorted(history)
        for start, following in zip(starts, starts[1:]):
            require(history[start] is None or history[start] < following, "overlapping vintages")
        require((day, value) == expected[period], "first-print mismatch")
        result.append(dict(series_id="CPIAUCNS", date=period.isoformat(),
                           realtime_start=day.isoformat(), value=text, release_kind="initial"))
    cpi.parse(result)
    return result
