"""No sockets. The adapter receives only invented Exchange responses."""
import io
import json
import unittest
from contextlib import redirect_stderr
from datetime import timedelta
from unittest.mock import patch

from research.datalake import coinbase as cb, lake

START = lake.parse("2021-01-01T00:00:00Z")
HOUR = timedelta(hours=1)


def candle(i):
    return [int((START+i*HOUR).timestamp()), 2, 6, 4, 5, 0]


class Candles(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch("socket.socket", side_effect=AssertionError("offline")))
        self.sleep = self.enterContext(patch.object(cb.time, "sleep"))

    def test_public_get(self):
        with patch.object(cb, "HTTPSConnection") as conn:
            response = conn.return_value.getresponse.return_value
            response.status = 200
            response.read.return_value = json.dumps([candle(0)]).encode()
            for symbol in lake.SYMBOLS:
                rows = list(cb.bars(symbol, "1Day", START, START+24*HOUR))
                self.assertEqual(rows, [dict(t=lake.stamp(START), o=4, h=6, l=2, c=5, v=0)])
                conn.assert_called_with("api.exchange.coinbase.com", timeout=15)
                conn.return_value.request.assert_called_with(
                    "GET", "/products/" + symbol.replace("/", "-") + "/candles?"
                    "start=2021-01-01T00%3A00%3A00Z&end=2021-01-01T00%3A00%3A00Z&granularity=86400",
                    headers={"User-Agent": "Gelt-Offline-Research/1.0"})
            self.assertEqual(conn.return_value.close.call_count, 6)
            response.read.return_value = b" " * 262145
            with self.assertRaises(ValueError):
                cb.get("BTC-USD", {})

    def test_paging(self):
        pages = [[candle(i) for i in reversed(range(300))], [candle(300), candle(299)]]
        with patch.object(cb, "get", side_effect=pages) as get:
            rows = list(cb.bars("SOL/USD", "1Hour", START, START+301*HOUR))
            self.assertEqual([r["t"] for r in rows], [lake.stamp(START+i*HOUR) for i in range(301)])
            self.assertEqual(get.call_count, 2)
            self.assertEqual(get.call_args.args, ("SOL-USD", dict(
                start=lake.stamp(START+300*HOUR), end=lake.stamp(START+300*HOUR), granularity=3600)))

    def test_rejection(self):
        for page in ({}, [candle(0)]*301, [candle(0), candle(0)], [candle(0), candle(1)],
                     [candle(2)], [[1, 2]], ["broken"]):
            self.reject(page)
        for index, value in enumerate([candle(0)[0]+1, 0, 3, False, float("nan"), -1]):
            bad = candle(0)
            bad[index] = value
            self.reject([bad])
        for end in (START, START+timedelta(seconds=1), START+300001*HOUR):
            with self.assertRaises(ValueError):
                list(cb.bars("BTC/USD", "1Hour", START, end))

    def reject(self, page):
        with patch.object(cb, "get", return_value=page), self.assertRaises(ValueError):
            list(cb.bars("BTC/USD", "1Hour", START, START+2*HOUR))

    def test_bounded_retries(self):
        log = io.StringIO()
        with patch.object(cb, "request") as req, redirect_stderr(log):
            req.side_effect = [(429, "6", b"private"), TimeoutError(), (503, "9", b""),
                               (200, None, b"[]")]
            self.assertEqual(cb.get("BTC-USD", {}), [])
            self.assertEqual(self.sleep.call_args_list[0].args, (6,))
            self.assertEqual(self.sleep.call_args_list[-1].args, (9,))
            for status, header, n in [(302, None, 1), (403, None, 1), (429, "100", 1), (500, None, 4)]:
                req.reset_mock()
                req.side_effect = [(status, header, b"private")] * n
                with self.assertRaises(RuntimeError):
                    cb.get("BTC-USD", {})
                self.assertEqual(req.call_count, n)
        self.assertNotIn("private", log.getvalue())
