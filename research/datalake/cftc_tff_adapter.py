"""CME Bitcoin futures-only TFF export plus separately attested original releases."""
import csv
from io import StringIO
import re

from research.datalake import vintage_cftc as cftc
from research.datalake.vintage_cftc import require

MARKET = "BITCOIN - CHICAGO MERCANTILE EXCHANGE"
CODE = "133741"
NAME = "Market_and_Exchange_Names"
CONTRACT = "CFTC_Contract_Market_Code"
DATE = "Report_Date_as_YYYY-MM-DD"
SHORT_DATE = "As_of_Date_In_Form_YYMMDD"
COUNTS = {
    "long": "Lev_Money_Positions_Long_All",
    "short": "Lev_Money_Positions_Short_All",
    "open_interest": "Open_Interest_All",
}


def table(raw):
    """Preserve header identity and row width before constructing dictionaries."""
    reader = csv.reader(StringIO(raw.decode("utf-8-sig"), newline=""), strict=True)
    header = next(reader, None)
    require(header and all(key and key == key.strip() and key.isprintable() for key in header)
            and len(set(k.casefold() for k in header)) == len(header), "CSV header")
    for values in reader:
        require(len(values) == len(header) and all(v.isprintable() for v in values), "CSV row")
        yield dict(zip(header, values, strict=True))


def publications(reports):
    """The release ledger pins both the clock and the originally published counts."""
    require(type(reports) is list and reports, "missing CFTC evidence")
    by_date = {}
    for entry in reports:
        require(type(entry) is dict and entry.keys() == {
            "report_date", "published_utc", "evidence", *COUNTS}
            and entry["evidence"] == "actual_initial_publication", "publication evidence")
        day = cftc.calendar_date(entry["report_date"])
        instant = cftc.utc(entry["published_utc"])
        require(day not in by_date and day < instant.date() and
                any((instant.hour, instant.minute, instant.second, instant.microsecond)),
                "ambiguous report or date-only placeholder")
        counts = {key: cftc.contracts(entry[key]) for key in COUNTS}
        by_date[day] = (entry["published_utc"], counts)
    return by_date


def normalize(raw, reports):
    pending = publications(reports)
    result = []
    for row in table(raw):
        require({NAME, CONTRACT, DATE, *COUNTS.values()} <= row.keys(), "TFF columns")
        # Check every report date, even for other contracts in an annual export.
        day = cftc.calendar_date(row[DATE].strip())
        if SHORT_DATE in row:
            require(row[SHORT_DATE].strip() == day.strftime("%y%m%d"), "conflicting TFF dates")
        if "FutOnly_or_Combined" in row:
            require(row["FutOnly_or_Combined"].strip() == "FutOnly", "futures only")
        market, code = row[NAME].strip(), row[CONTRACT].strip()
        require(market and re.fullmatch(r"[A-Z0-9]{6}", code), "contract identity")
        require((market == MARKET) == (code == CODE), "conflicting market identity")
        if code != CODE:
            continue
        require(day in pending, "unattested or duplicate BTC report")
        timestamp, original = pending.pop(day)
        counts = {key: cftc.contracts(row[column].strip()) for key, column in COUNTS.items()}
        require(counts == original, "original counts mismatch")
        result.append(dict(market="BTC", trader_class="leveraged_money", release_kind="initial",
                           report_date=day.isoformat(), published_utc=timestamp, **counts))
    require(result and not pending, "incomplete TFF export")
    result.sort(key=lambda row: row["report_date"])
    book = cftc.parse(result)
    require([r.report_date.isoformat() for r in book.releases] ==
            [r["report_date"] for r in result], "out-of-order publications")
    return result
