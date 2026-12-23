"""Normalized, invented weekday sessions and total-return bars only."""
from pathlib import Path
import socket
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import alpaca_etf as etf, lake


def fixture():
    # A synthetic Monday origin and one explicitly scheduled weekday closure.
    weekdays = [1609718400 + i*etf.DAY for i in range(140) if i % 7 < 5]
    schedule = dict(closures=[weekdays.pop(25)], sessions=weekdays)
    bars = {}
    for j, symbol in enumerate(etf.SYMBOLS):
        rows = []
        for i, t in enumerate(weekdays[:4*len(weekdays)//5]):
            value = str(100+i+j) + ".000000000000000001"
            rows.append(dict(session=t, o=value, h=value, l=value, c=value, v="1"))
        bars[symbol] = rows
    return schedule, lake.digest(lake.encode(schedule)), dict(provenance=etf.provenance(), bars=bars)


class AdjustedETF(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "getaddrinfo", "create_connection"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory())) / "lake"

    def test_separate_source(self):
        schedule, pin, response = fixture()
        source = lake.store_etf(self.root, schedule, pin, response)
        parent, objects = etf.source_catalog(schedule, pin, response)
        self.assertEqual(source, lake.digest(lake.encode(parent)))
        self.assertEqual(len(objects), 8)
        self.assertEqual(set(parent["series"]), {"IBIT", "ETHA", "SPY", "QQQ", "SMH", "GLD", "TLT", "XLE"})
        self.assertEqual(set(lake.PROVIDERS), {"coinbase", "alpaca"})
        with self.assertRaises(lake.CatalogError):
            lake.catalog(self.root)
        with self.assertRaises(FileExistsError):
            lake.store_etf(self.root, schedule, pin, response)

    def test_no_implicit_adjustment(self):
        for key, value in (("adjustment", "split"), ("adjustment", "raw"), ("adjustment", None),
                           ("dividends", False), ("splits", 1), ("total_return", "true"),
                           ("timeframe", "1h"), ("feed", "us")):
            schedule, pin, response = fixture()
            response["provenance"][key] = value
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                lake.store_etf(self.root, schedule, pin, response)
        for key in etf.provenance():
            schedule, pin, response = fixture()
            del response["provenance"][key]
            with self.assertRaises(ValueError):
                lake.store_etf(self.root, schedule, pin, response)
        self.assertFalse(self.root.exists())

    def test_exact_calendar_and_prices(self):
        for mutate in (lambda b: b.pop("IBIT"), lambda b: b.update(SPYX=[]),
                       lambda b: b["SPY"].pop(5), lambda b: b["TLT"].reverse(),
                       lambda b: b["QQQ"].append(b["QQQ"][-1]),
                       lambda b: b["SMH"][2].update(session=b["SMH"][1]["session"]),
                       lambda b: b["GLD"][0].update(h="1"), lambda b: b["XLE"][0].update(v="-1"),
                       lambda b: b["ETHA"][0].update(c="NaN"), lambda b: b["SPY"][0].update(o=1)):
            schedule, pin, response = fixture()
            mutate(response["bars"])
            with self.assertRaises(ValueError):
                lake.store_etf(self.root, schedule, pin, response)
        schedule, pin, response = fixture()
        schedule["sessions"].pop(6)
        for wrong in (pin, lake.digest(lake.encode(schedule))):
            with self.assertRaises(ValueError):
                lake.store_etf(self.root, schedule, wrong, response)
        self.assertFalse(self.root.exists())


def provider_contract_fixture():
    """Invented inputs only. Construct the expected provider pins independently."""
    schedule, calendar_pin, response = fixture()
    origin = dict(source="alpaca:stocks", feed="iex", timeframe="1d",
                  adjustment="all", splits=True, dividends=True, total_return=True)
    response["provenance"] = origin
    sessions = schedule["sessions"]
    prefix = sessions[:79]
    series = {}
    for symbol, rows in response["bars"].items():
        obj = dict(symbol=symbol, provenance=origin, bars=rows)
        projected = [dict(ts=r["session"], o=r["o"], h=r["h"], l=r["l"], c=r["c"]) for r in rows]
        series[symbol] = dict(sha256=lake.digest(lake.encode(obj)), count=79,
                              start=prefix[0], end_exclusive=sessions[79],
                              sessions_sha256=lake.digest(lake.encode(prefix)),
                              trainval_sha256=lake.digest(lake.encode(dict(obj, bars=projected))),
                              provenance=origin)
    parent = dict(schema="gelt.alpaca-etf.provider-train-val.v1", synthetic=False, series=series,
                  calendar=schedule, calendar_sha256=calendar_pin, provenance=origin)
    return schedule, calendar_pin, response, lake.digest(lake.encode(parent))


class ProviderMetadata(unittest.TestCase):
    def test_explicit_pins_and_source(self):
        schedule, cal, response, pin = provider_contract_fixture()
        parent, _ = etf.source_catalog(schedule, cal, response, source_pin=pin)
        self.assertIs(parent["synthetic"], False)
        self.assertEqual(parent["calendar_sha256"], cal)
        for wrong in (None, "b"*64):
            with self.assertRaises(ValueError):
                etf.source_catalog(schedule, cal, response, source_pin=wrong)
            with self.assertRaises(ValueError):
                etf.source_catalog(schedule, wrong, response, source_pin=pin)
        for key, bad in (("source", "fixture:alpaca-etf"), ("feed", "synthetic"),
                         ("feed", "unrecognized"), ("adjustment", "raw"), ("splits", False)):
            with self.subTest(key=key), self.assertRaises(ValueError):
                changed = dict(response, provenance=dict(response["provenance"], **{key: bad}))
                etf.source_catalog(schedule, cal, changed, source_pin=pin)
        with self.assertRaises(ValueError):
            etf.source_catalog(schedule, cal, fixture()[2], source_pin=pin)
