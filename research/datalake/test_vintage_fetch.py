"""Offline public-wire fixtures. No provider accounts, archives or sockets."""
from http.client import HTTPException
from io import BytesIO, StringIO
import os
from pathlib import Path
import ssl
import stat
import tempfile
import unittest
from unittest.mock import call, patch
from urllib.parse import parse_qs, urlsplit

from research.datalake import vintage_fetch as fetch
from research.factory.ledger import decode, digest, encode


def attestation():
    # Independent July first print from the BLS release of August 12.
    return dict(cutoff_utc="2025-09-11T00:00:00Z", holdout_materialized=False,
                cftc_reports=[dict(report_date="2025-01-07", published_utc="2025-01-13T20:30:00Z",
                                   evidence="actual_initial_publication",
                                   long=30, short=20, open_interest=100)],
                cpi_ledger=dict(series_id="CPIAUCNS", first_month="2025-07-01",
                                last_month="2025-07-01", first_prints=[
                                    dict(observation_date="2025-07-01",
                                         realtime_start="2025-08-12", value="323.048")]))


def position():
    return dict(market_and_exchange_names="BITCOIN - CHICAGO MERCANTILE EXCHANGE",
                cftc_contract_market_code="133741", report_date_as_yyyy_mm_dd="2025-01-07T00:00:00.000",
                lev_money_positions_long="30", lev_money_positions_short="20",
                open_interest_all="100")


JULY = b"observation_date,CPIAUCNS_20250812\n2025-07-01,323.048\n"


class Response(BytesIO):
    def __init__(self, data, status=200, **headers):
        super().__init__(data)
        self.status = status
        self.getheader = headers.get


class SlowBody(Response):
    def read(self, size):
        raise TimeoutError("private-token")


class Fetch(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.out = self.root/"new"
        self.doc = attestation()
        self.enterContext(patch("socket.socket", side_effect=AssertionError("unexpected network")))
        self.https = self.enterContext(patch.object(fetch, "HTTPSConnection"))
        self.connection = self.https.return_value
        self.clock = 0
        self.enterContext(patch.object(fetch.time, "monotonic", side_effect=lambda: self.clock))
        self.enterContext(patch.object(fetch.time, "time", return_value=0))
        self.enterContext(patch.object(fetch.random, "random", return_value=0.25))
        self.enterContext(patch.object(fetch.signal, "getitimer", return_value=(0, 0)))
        self.enterContext(patch.object(fetch.signal, "setitimer"))
        self.enterContext(patch.object(fetch.signal, "signal"))
        self.sleep = self.enterContext(patch.object(fetch.time, "sleep", side_effect=self.advance))
        self.log = self.enterContext(patch("sys.stderr", new_callable=StringIO))

    def advance(self, seconds):
        self.clock += seconds

    def run_stage(self, *responses, out=None, pin=None):
        self.connection.getresponse.side_effect = responses
        raw = encode(self.doc)
        return fetch.stage(raw, pin or digest(raw), out or self.out)

    def test_bounded_get_and_pins(self):
        manifest_pin = self.run_stage(Response(encode([position()])), Response(JULY))
        self.assertEqual([c.args for c in self.https.call_args_list],
                         [("publicreporting.cftc.gov",), ("alfred.stlouisfed.org",)])
        self.assertTrue(all(c.kwargs == {"timeout": 12} for c in self.https.call_args_list))
        self.assertEqual(self.connection.close.call_count, 2)
        tff, alfred = self.connection.request.call_args_list
        for call in (tff, alfred):
            self.assertEqual(call.args[0], "GET")
            self.assertEqual(len(call.args), 2)
            self.assertEqual(call.kwargs, {})
        first, second = (urlsplit(c.args[1]) for c in (tff, alfred))
        self.assertEqual(first.path, "/resource/gpe5-46if.json")
        self.assertEqual(parse_qs(first.query)["$where"],
                         ["cftc_contract_market_code='133741' AND "
                          "report_date_as_yyyy_mm_dd in ('2025-01-07T00:00:00.000')"])
        self.assertEqual(second.path, "/graph/alfredgraph.csv")
        self.assertEqual(parse_qs(second.query), {"id": ["CPIAUCNS"], "vintage_date": ["2025-08-12"],
                                                 "cosd": ["2025-07-01"], "coed": ["2025-07-01"]})
        self.assertEqual(stat.S_IMODE(self.out.stat().st_mode), 0o700)
        self.assertEqual(sorted(f.name for f in self.out.iterdir()),
                         ["alfred.json", "releases.json", "tff.csv"])
        for path in self.out.iterdir():
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
        raw = (self.out/"releases.json").read_bytes()
        self.assertEqual(digest(raw), manifest_pin)
        self.assertEqual(decode(raw), dict(attestation(), schema="gelt.vintage.releases.v1",
                                          cftc_sha256=digest((self.out/"tff.csv").read_bytes()),
                                          alfred_sha256=digest((self.out/"alfred.json").read_bytes())))
        self.https.reset_mock()
        with self.assertRaises(ValueError):
            self.run_stage()
        self.https.assert_not_called()

    def test_independent_evidence_before_http(self):
        cutoff = "2025-09-11T00:00:00Z"
        for key, value in (("cutoff_utc", "2025-09-12T00:00:00Z"), ("holdout_materialized", 0),
                           ("holdout_materialized", True), ("cpi_ledger", {}), ("cftc_reports", []),
                           ("url", "https://example.invalid"), ("api_key", "dummy")):
            self.doc = dict(attestation(), **{key: value})
            with self.subTest(key=key), self.assertRaises(ValueError):
                self.run_stage()
        for key, value in (("published_utc", cutoff), ("report_date", cutoff[:10]),
                           ("published_utc", "2025-01-10T20:30:00Z"),
                           ("published_utc", "2025-01-13T00:00:00Z"), ("long", 150),
                           ("evidence", "assumed")):
            self.doc = attestation()
            self.doc["cftc_reports"][0][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                self.run_stage()
        for period, release in (("2025-07-01", "2025-08-11"),
                                ("2025-08-01", "2025-09-11"), ("2025-08-01", "2025-09-10"),
                                ("2025-09-11", "2025-10-01"), ("2025-07-01", "2025-09-11")):
            self.doc = attestation()
            ledger = self.doc["cpi_ledger"]
            ledger["first_month"] = ledger["last_month"] = period
            ledger["first_prints"][0].update(observation_date=period, realtime_start=release)
            with self.subTest(period=period, release=release), self.assertRaises(ValueError):
                self.run_stage()
        self.doc = attestation()
        with self.assertRaises(ValueError):
            self.run_stage(pin="0"*64)
        self.https.assert_not_called()
        self.assertFalse(self.out.exists())

    def test_tff_coverage_identity_and_clocks(self):
        micro = dict(position(), cftc_contract_market_code="133742",
                     market_and_exchange_names="MICRO BITCOIN - CHICAGO MERCANTILE EXCHANGE")
        for rows in ([], [micro], [position(), micro], [position(), position()],
                     [dict(position(), cftc_contract_market_code="133742")],
                     [dict(position(), report_date_as_yyyy_mm_dd="2025-09-11T00:00:00.000")],
                     [dict(position(), published_utc="2025-09-11T00:00:00Z")],
                     [dict(position(), lev_money_positions_short="19")],
                     [dict(position(), open_interest_all=100)]):
            with self.subTest(rows=rows), self.assertRaises(ValueError):
                self.run_stage(Response(encode(rows)))
            self.assertFalse(self.out.exists())

    def test_no_revised_fallback_or_adjacent_month(self):
        for bad in (JULY.replace(b"323.048", b"322.561"), JULY.replace(b"_20250812", b""),
                    JULY.replace(b"20250812", b"20250813"), JULY.replace(b"20250812", b"20250911"),
                    JULY.replace(b"2025-07-01", b"2025-09-11"), JULY.replace(b"CPIAUCNS", b"CPIAUCSL"),
                    JULY+b"2025-07-01,323.048\n", JULY+b"2025-09-11,999\n",
                    b"observation_date,CPIAUCNS_20250812,realtime_end\n2025-07-01,323.048,2025-09-11\n",
                    b"<html>login</html>", b""):
            with self.subTest(raw=bad), self.assertRaises(ValueError):
                self.run_stage(Response(encode([position()])), Response(bad))
            self.assertFalse(self.out.exists())

    def test_transient_retries_only_the_same_get(self):
        unavailable = Response(b"Service Unavailable", 503,
                               **{"Retry-After": "Thu, 01 Jan 1970 00:00:06 GMT"})
        limited = Response(b"private-token", 429, **{"Retry-After": "4"})
        self.run_stage(unavailable, Response(encode([position()])), limited,
                       SlowBody(b""), Response(JULY))
        self.assertEqual(self.sleep.call_args_list, [call(6), call(4), call(2.25)])
        first, second, third, fourth, fifth = self.connection.request.call_args_list
        self.assertEqual(first, second)
        self.assertEqual(third, fourth)
        self.assertEqual(third, fifth)
        self.assertEqual(self.connection.close.call_count, 5)
        self.assertNotIn("private-token", self.log.getvalue())
        events = [decode(line.encode()) for line in self.log.getvalue().splitlines()]
        self.assertEqual([e["status"] for e in events], [503, 429, None])
        self.assertEqual([e["body"] for e in events], ["Service Unavailable", None, None])
        self.assertTrue(all(e["retry"] and not e["exhausted"] for e in events))
        self.assertTrue((self.out/"releases.json").is_file())

    def test_retry_exhaustion_and_deadline(self):
        with self.assertRaises(ValueError):
            self.run_stage(*[Response(b"private-token", 503) for _ in range(3)])
        self.assertEqual(self.connection.request.call_count, 3)
        self.assertEqual(self.sleep.call_args_list, [call(1.25), call(2.25)])
        self.assertTrue(decode(self.log.getvalue().splitlines()[-1].encode())["exhausted"])
        self.assertNotIn("private-token", self.log.getvalue())
        self.sleep.reset_mock()
        self.https.reset_mock()
        with self.assertRaises(ValueError):
            self.run_stage(Response(b"rate", 429, **{"Retry-After": "34"}))
        self.assertEqual(self.connection.request.call_count, 1)
        self.sleep.assert_not_called()
        self.https.reset_mock()
        self.sleep.side_effect = lambda _: self.advance(46)
        with self.assertRaises(ValueError):
            self.run_stage(TimeoutError())
        self.assertEqual(self.connection.request.call_count, 1)
        self.assertFalse(self.out.exists())

    def test_nontransient_http_failure_is_terminal(self):
        for error in (Response(b"redirect", 302, Location="https://example.invalid/"),
                      Response(b"auth", 401), Response(b"refused", 403), SlowBody(b"", 403),
                      Response(b"missing", 404),
                      Response(b"x"*(fetch.LIMIT+1)), Response(JULY, **{"Content-Length": "400"}),
                      Response(JULY, **{"Content-Encoding": "gzip"}),
                      ssl.SSLCertVerificationError(), HTTPException()):
            self.https.reset_mock()
            with self.subTest(error=error), self.assertRaises(fetch.ERRORS):
                self.run_stage(Response(encode([position()])), error)
            self.assertEqual(self.https.call_count, 2)
            self.assertEqual(self.connection.close.call_count, 2)
            self.sleep.assert_not_called()
            self.assertFalse(self.out.exists())

    def test_private_new_destination_only(self):
        link = self.root/"link"
        link.symlink_to(self.root)
        dangling = self.root/"dangling"
        dangling.symlink_to(self.root/"absent")
        shared = self.root/"shared"
        shared.mkdir()
        shared.chmod(0o755)
        for out in (link, dangling, link/"out", shared/"out", self.root/".."/"out",
                    Path("relative"), self.root/"SEALED-HOLDOUT-2025", self.root/"sealed-Holdout-x"/"out",
                    self.root/"gelt-datalake"/"out", self.root/"etf-8-1d-catalog"/"out"):
            with self.subTest(out=out), self.assertRaises((OSError, ValueError)):
                self.run_stage(out=out)
        self.https.assert_not_called()

    def test_replaced_parent_during_requests(self):
        parent = self.root/"stage"
        parent.mkdir(mode=0o700)
        moved = self.root/"moved"

        def replies():
            yield Response(encode([position()]))
            parent.rename(moved)
            parent.mkdir(mode=0o700)
            yield Response(JULY)

        self.connection.getresponse.side_effect = replies()
        raw = encode(self.doc)
        with self.assertRaises(ValueError):
            fetch.stage(raw, digest(raw), parent/"new")
        self.assertFalse((moved/"new").exists())
        self.assertFalse((parent/"new").exists())

    def test_missing_or_ambiguous_evidence(self):
        raw = encode(self.doc)
        for bad in (b"", raw.replace(b'"cftc_reports":', b'"cftc_reports":[],"cftc_reports":'),
                    b"x"*(fetch.LIMIT+1), encode(dict(self.doc, cftc_reports=self.doc["cftc_reports"]*2))):
            with self.assertRaises(ValueError):
                fetch.stage(bad, digest(bad), self.out)
        self.https.assert_not_called()

    def test_no_partial_publication(self):
        with patch.object(os, "fsync", side_effect=[None, None, OSError()]):
            with self.assertRaises(OSError):
                self.run_stage(Response(encode([position()])), Response(JULY))
        self.assertFalse(self.out.exists())

    def test_unavailable_cli(self):
        raw = encode(self.doc)
        self.connection.getresponse.side_effect = [Response(encode([position()])), Response(b"key", 403)]
        with patch("sys.stdin") as stdin, patch("sys.stdout", new_callable=StringIO) as stdout:
            stdin.buffer = BytesIO(raw)
            with self.assertRaisesRegex(SystemExit, "^UNAVAILABLE"):
                fetch.main(["--out", str(self.out), "--evidence-sha256", digest(raw)])
            self.assertEqual(stdout.getvalue(), "")
        self.assertFalse(self.out.exists())


if __name__ == "__main__":
    unittest.main()
