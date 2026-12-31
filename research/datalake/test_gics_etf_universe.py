"""Invented UTC sessions, prices and membership evidence in temporary directories."""
from copy import deepcopy
import hashlib
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import gics_etf_universe as gate


END = 1757548800
DAY = 86400
DATES = [END - i * DAY for i in range(1288, 0, -1)]
BILLS = "gelt.tbill-etf-train-val.v1"
SECTORS = "gelt.gics11-etf-train-val.v1"
GICS = "BIL GLD IEF SPY TLT XLB XLC XLE XLF XLI XLK XLP XLRE XLU XLV XLY".split()
UNPROVEN = "SURVIVORSHIP_BIAS_UNPROVEN"


def encode(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":")).encode()


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def write_manifest(root, m):
    # The envelope can be formatted. Only its nested manifest is hashed.
    doc = dict(manifest=m, sha256=digest(encode(m)))
    (root / "manifest.json").write_text(json.dumps(doc, indent=1), encoding="utf-8")


def put(root, m, symbol, raw):
    pin = digest(raw)
    (root / (pin + ".json")).write_bytes(raw)
    m["trainval"][symbol] = pin


def fixture(root, schema=BILLS, feed="iex", **overrides):
    origin = dict(source="alpaca:stocks", feed=feed, timeframe="1d", adjustment="all",
                  splits=True, dividends=True, total_return=True)
    origin.update(overrides)
    symbols = GICS.copy() if schema == SECTORS else ["BIL", "SGOV"]
    m = dict(schema=schema, symbols=symbols, end=END, holdout_materialized=False,
             sessions=DATES.copy(), total_common_sessions=1288, timeframe="1d",
             provenance=origin, trainval={})
    bars = [dict(ts=t, o="9.999999999999999999", h="11", l="9", c="10") for t in DATES]
    for symbol in symbols:
        put(root, m, symbol, encode(dict(symbol=symbol, provenance=origin, bars=bars)))
    write_manifest(root, m)
    return m


def stock():
    def span(start, end):
        return dict(symbol="XYZ", index="TEST", known_at=start-1,
                    effective_from=start, effective_to=end)

    return dict(schema="gelt.single-stock.v1", symbol="XYZ", index="TEST",
                mode="historical_backtest", start=DATES[1], end=DATES[10],
                membership_intervals=[span(DATES[0], DATES[6]), span(DATES[6], DATES[12])],
                delisting_return_policy="require_delisting_return")


class UniverseTest(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))
        self.tmp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.root = self.tmp / "private-input"
        self.root.mkdir()

    def invalid(self):
        with self.assertRaises((ValueError, OSError)):
            gate.validate_directory(self.root)

    def cli(self, status, *args):
        proc = subprocess.run([sys.executable, "-B", "-m", "research.datalake.gics_etf_universe",
                               "validate", "--dir", str(self.root), *args],
                              capture_output=True, text=True, check=False)
        self.assertEqual(proc.returncode, status, proc.stderr)
        self.assertEqual(proc.stderr, "")
        self.assertNotIn(str(self.root), proc.stdout)
        return json.loads(proc.stdout)

    def test_bills_cli_and_fixed_errors(self):
        m = fixture(self.root)
        self.assertEqual(self.cli(0), dict(schema=BILLS, symbols=2, feed="iex", tier3_locked=True,
                                           total_common_sessions=1288, holdout_materialized=False))
        payload = self.root / (m["trainval"]["SGOV"] + ".json")
        payload.write_bytes(payload.read_bytes().replace(b'"11"', b'"12"', 1))
        error = dict(error="INVALID_DATASET", tier3_locked=True)
        self.assertEqual(self.cli(2), error)
        self.assertEqual(self.cli(2, "--private-argument"), error)

    def test_all_sectors_sip(self):
        m = fixture(self.root, SECTORS, "sip")
        result = gate.validate_directory(self.root)
        self.assertEqual((result["schema"], result["symbols"], result["feed"]), (SECTORS, 16, "sip"))
        m["symbols"][-1] = "XYZ"
        write_manifest(self.root, m)
        self.invalid()

    def test_header_even_with_recomputed_checksum(self):
        m = fixture(self.root)
        pins = m["trainval"]
        for key, value in (
            ("holdout_materialized", True), ("holdout_materialized", 0),
            ("end", END + DAY), ("end", float(END)), ("schema", SECTORS),
            ("schema", "unknown"), ("symbols", ["SGOV", "BIL"]), ("timeframe", "1h"),
            ("total_common_sessions", 1287), ("total_common_sessions", 1288.0),
            ("sessions", DATES[1:]), ("sessions", DATES[:-1] + [END]),
            ("sessions", DATES[:-1] + [DATES[-2]]), ("sessions", DATES[::-1]),
            ("sessions", [DATES[0]+1] + DATES[1:]), ("sessions", [False] + DATES[1:]),
            ("trainval", {"BIL": pins["BIL"]}), ("trainval", dict(pins, XYZ="d"*64)),
            ("trainval", dict(pins, BIL=pins["SGOV"])), ("trainval", dict(pins, BIL="../outside")),
            ("feed", "sip"), ("start", DATES[1]), ("trainval_sessions", 1287),
        ):
            with self.subTest(field=key, value=str(value)[:25]):
                write_manifest(self.root, dict(m, **{key: value}))
                self.invalid()
        for key in m:
            with self.subTest(missing=key):
                write_manifest(self.root, {k: v for k, v in m.items() if k != key})
                self.invalid()

    def test_manifest_checksum_duplicate_keys_and_bad_json(self):
        m = fixture(self.root)
        raw = encode(dict(manifest=m, sha256=digest(encode(m))))
        path = self.root / "manifest.json"
        for bad in (raw.replace(b'"iex"', b'"sip"'), b'{', b'\xff', raw + b'{}',
                    raw.replace(b'"end":', b'"end":1,"end":'), b'{"manifest":NaN}'):
            path.write_bytes(bad)
            self.invalid()

    def test_consistently_invalid_provenance(self):
        for key, value in (("feed", "synthetic"), ("feed", ["iex", "sip"]), ("splits", 1),
                           ("dividends", False), ("total_return", "true"), ("timeframe", "1h"),
                           ("adjustment", "split"), ("source", "other")):
            with self.subTest(key=key):
                # Even unanimous provenance must satisfy the feed and adjustment rules.
                with tempfile.TemporaryDirectory(dir=self.tmp) as tmp:
                    fixture(Path(tmp), **{key: value})
                    with self.assertRaises(ValueError):
                        gate.validate_directory(tmp)

    def test_rehashed_payloads(self):
        m = fixture(self.root)
        path = self.root / (m["trainval"]["BIL"] + ".json")
        raw = path.read_bytes()
        path.unlink()
        for mutate in (
            lambda obj: obj.update(symbol="SGOV"),
            lambda obj: obj["provenance"].update(feed="sip"),
            lambda obj: obj["provenance"].update(splits=1),
            lambda obj: obj.pop("provenance"),
            lambda obj: obj["bars"].pop(),
            lambda obj: obj["bars"].append(obj["bars"][-1]),
            lambda obj: obj["bars"][-1].update(ts=END),
            lambda obj: obj["bars"][1].update(ts=DATES[0]),
            lambda obj: obj["bars"][0].update(ts=DATES[0]-DAY),
            lambda obj: obj["bars"][0].update(ts=float(DATES[0])),
            lambda obj: obj["bars"][0].update(feed="sip"),
            lambda obj: obj["bars"][0].update(l="10.1", o="11"),
            lambda obj: obj["bars"][0].update(l="10"),
            lambda obj: obj["bars"][0].update(h="9.999999999999999999"),
            lambda obj: obj["bars"][0].update(o="11.1"),
            lambda obj: obj["bars"][0].update(l="0"),
            lambda obj: obj["bars"][0].update(c="NaN"),
            lambda obj: obj["bars"][0].update(c="1e1"),
            lambda obj: obj["bars"][0].update(c=10),
            lambda obj: obj["bars"][0].pop("h"),
        ):
            obj = json.loads(raw)
            mutate(obj)
            with self.subTest(line=mutate.__code__.co_firstlineno):
                put(self.root, m, "BIL", encode(obj))
                write_manifest(self.root, m)
                self.invalid()
                (self.root / (m["trainval"]["BIL"] + ".json")).unlink()
        for bad in (raw + b"\n", raw.replace(b'"ts":', b'"ts":0,"ts":', 1)):
            put(self.root, m, "BIL", bad)
            write_manifest(self.root, m)
            self.invalid()
            (self.root / (m["trainval"]["BIL"] + ".json")).unlink()

    def test_exact_inventory_and_no_links(self):
        m = fixture(self.root)
        extra = self.root / ".extra"
        extra.touch()
        self.invalid()
        extra.unlink()
        link = self.tmp / "link"
        link.symlink_to(self.root, target_is_directory=True)
        with self.assertRaises(OSError):
            gate.validate_directory(link)
        parent = self.tmp / "parent"
        parent.symlink_to(self.tmp, target_is_directory=True)
        with self.assertRaises(OSError):
            gate.validate_directory(parent / self.root.name)
        with self.assertRaises(ValueError):
            gate.validate_directory(self.root / ".." / self.root.name)
        for name in ("manifest.json", m["trainval"]["SGOV"] + ".json"):
            path = self.root / name
            outside = self.tmp / name
            path.rename(outside)
            self.invalid()
            path.symlink_to(outside)
            self.invalid()
            path.unlink()
            path.hardlink_to(outside)
            self.invalid()
            path.unlink()
            outside.rename(path)

    def test_stock_cli(self):
        m = stock()
        del m["membership_intervals"]
        write_manifest(self.root, m)
        self.assertEqual(self.cli(2), dict(error=UNPROVEN, tier3_locked=True))
        write_manifest(self.root, dict(schema=m["schema"], symbol="XYZ", mode="forward_shadow_only"))
        self.assertEqual(self.cli(0), dict(historical_backtest_allowed=False, tier3_locked=True))


class StockTest(unittest.TestCase):
    def unproven(self, m):
        with self.assertRaisesRegex(ValueError, "^" + UNPROVEN + "$"):
            gate.validate_single_stock_manifest(m)

    def test_forward_only(self):
        m = dict(symbol="XYZ", mode="forward_shadow_only", historical_backtest_allowed=False)
        self.assertIs(gate.validate_single_stock_manifest(m)["historical_backtest_allowed"], False)
        for flag in (True, 0, None):
            self.unproven(dict(m, historical_backtest_allowed=flag))
        self.unproven(dict(m, start=DATES[0], end=END))

    def test_historical_requires_both_proofs(self):
        m = stock()
        m["membership_intervals"][1]["known_at"] = DATES[6]
        m["end"] = DATES[12]
        self.assertIs(gate.validate_single_stock_manifest(m)["historical_backtest_allowed"], True)
        for field in m.keys() - {"schema"}:
            self.unproven({k: v for k, v in m.items() if k != field})
        for policy in ("", " ", "ignore", "drop_delisted", True, {}):
            self.unproven(dict(m, delisting_return_policy=policy))
        for proof in (None, [], [True], "current_members", m["membership_intervals"][:1],
                      m["membership_intervals"][::-1]):
            self.unproven(dict(m, membership_intervals=proof))
        self.unproven(dict(m, mode="shadow"))
        self.unproven(dict(m, end=END+DAY))
        self.unproven(dict(m, start=m["end"]))
        self.unproven(dict(m, historical_backtest_allowed=False))

    def test_interval_identity_coverage_and_causality(self):
        original = stock()
        for i, changes in (
            (0, dict(effective_from=DATES[2])), (0, dict(effective_to=DATES[5])),
            (0, dict(effective_to=DATES[7])), (1, dict(effective_to=DATES[9])),
            (1, dict(effective_to=DATES[6])), (1, dict(known_at=DATES[6]+1)),
            (0, dict(known_at=True)), (0, dict(symbol="ABC")), (1, dict(index="OTHER")),
            (0, dict(effective_from=None)), (1, dict(effective_to=END+DAY)),
        ):
            with self.subTest(i=i, changes=changes):
                m = deepcopy(original)
                m["membership_intervals"][i].update(changes)
                self.unproven(m)
        for key in original["membership_intervals"][0]:
            m = deepcopy(original)
            del m["membership_intervals"][0][key]
            self.unproven(m)

    def test_optional_canonical_manifest_metadata(self):
        m = {
            "schema": "gelt.tbill-etf-train-val.v1",
            "symbols": ["BIL", "SGOV"],
            "sessions": DATES,
            "total_common_sessions": len(DATES),
            "trainval_sessions": len(DATES),
            "start": DATES[0],
            "start_utc": gate._utc(DATES[0]),
            "end": END,
            "end_exclusive_utc": gate._utc(END),
            "validation": DATES[100],
            "validation_utc": gate._utc(DATES[100]),
            "holdout_end": END + 86400,
            "holdout_materialized": False,
            "calendar_sha256": "a" * 64,
            "timeframe": "1d",
            "venue": "alpaca-etf",
            "provenance": {
                "source": "alpaca:stocks", "feed": "sip", "adjustment": "all",
                "timeframe": "1d", "splits": True, "dividends": True, "total_return": True,
            },
            "trainval": {"BIL": "1" * 64, "SGOV": "2" * 64},
        }
        gate._header(m)
        for bad in (
            {"calendar_sha256": "not-hex"},
            {"start_utc": "2020-01-01T00:00:00Z"},
            {"end_exclusive_utc": "2025-09-12T00:00:00Z"},
            {"validation": END},
            {"validation": DATES[0]},
            {"validation_utc": "2024-01-01T00:00:00Z"},
            {"holdout_end": END},
            {"holdout_end": END + 3600},
            {"unexpected_key": True},
        ):
            with self.subTest(bad=bad):
                with self.assertRaisesRegex(ValueError, gate.INVALID):
                    gate._header(dict(m, **bad))
        without_validation = {k: v for k, v in m.items() if k != "validation"}
        with self.assertRaisesRegex(ValueError, gate.INVALID):
            gate._header(without_validation)


if __name__ == "__main__":
    unittest.main()
