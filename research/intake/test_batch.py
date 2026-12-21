"""Linux offline integration and bounded loopback RSS tests."""
import contextlib
import http.client
import http.server
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

HERE = Path("research/intake")
sys.path.insert(0, str(HERE.resolve()))
import batch
import feeds

PACKET = Path("pkg/rules/testdata/btc-native.json")
PLAN = HERE / "fixture/plan.json"
TAPE = HERE / "fixture/tape.json"
PLAN_PIN = "b6fb0e53b9227d094315a62e678a5025db614aa958e66ec8d9fbaf49b7f4d852"
PIN = "70549872302c4db19113e9e5708443e725bf9858b7248897e08247876f62737b"


class Batch(unittest.TestCase):
    def test_smoke(self):
        with tempfile.TemporaryDirectory() as work:
            root = Path(work)

            def execute(name, *args):
                out = root / name
                subprocess.run([sys.executable, "-I", "-S", "-B", HERE / "batch.py",
                                "--out", out, *args], check=True)
                report = json.loads((out / "candidates.json").read_bytes())
                details = (out / "candidates.md").read_text().split("## ")[1:]
                self.assertEqual([json.loads(block.split("\n", 1)[1]) for block in details],
                                 report["candidates"])
                return report["candidates"]

            original = json.loads(PACKET.read_bytes())
            conflict = root / "conflict"
            original["packet"]["hypothesis"] += " changed"
            conflict.write_text(json.dumps(original))
            missing = root / "missing"
            del original["packet"]["rights"]
            missing.write_text(json.dumps(original))
            bad = root / "bad"
            bad.write_text('{"packet":1,"PACKET":2}')
            oversized = root / "large"
            oversized.write_bytes(b"x" * (batch.LIMIT + 1))
            args = [bad, oversized, missing, PACKET, conflict, PACKET, HERE / "momentum.json",
                    HERE / "roc.json", "--plan", PLAN, PLAN_PIN, "--fixture-tape", TAPE, PIN]
            rows = execute("first", *args)
            execute("second", *args)
            for name in ("candidates.json", "candidates.md"):
                self.assertEqual((root / "first" / name).read_bytes(),
                                 (root / "second" / name).read_bytes())
            self.assertEqual([r["reason"] for r in rows], [
                "invalid_packet", "oversized_packet", "missing_evidence", "synthetic_fixture",
                "revision_conflict", "duplicate_config", "native_config_required",
                "native_config_required"])
            self.assertTrue(all(r["rank"] is None for r in rows))
            score = rows[3]
            self.assertEqual(score["compiler"]["sha256"], json.loads(PLAN.read_bytes())["ConfigSHA256"])
            self.assertEqual(score["fixture_receipt"]["status"], "PASS")
            self.assertEqual(score["scored_bars"], 2)
            self.assertGreater(score["net_units"], 0)
            self.assertEqual(score["costs"]["FeeBps"], "25")
            self.assertEqual(score["dataset_sha256"], PIN)
            self.assertEqual(execute("wrong", PACKET, "--plan", PLAN, PLAN_PIN,
                                     "--authorized-tape", TAPE, "0"*64)[0]["reason"], "changed_dataset")
            # Invented native-format inputs exercise ranking only. The original
            # plan now mismatches the tape, while a second selection can score.
            alternate = root / "alternate"
            candidate = json.loads(PACKET.read_bytes())
            candidate["packet"]["strategy_id"] = "btc.alternate"
            alternate.write_text(json.dumps(candidate))
            unscored = execute("none", PACKET, alternate)
            self.assertEqual(unscored[0]["reason"], "missing_tape")
            tape = root / "local-tape"
            tape.write_bytes(TAPE.read_bytes().replace(b"invented-fixture", b"local-test"))
            plan = root / "local-plan"
            selection = json.loads(PLAN.read_bytes())
            selection.update(Source="local-test", ConfigSHA256=unscored[1]["compiler"]["sha256"])
            plan.write_text(json.dumps(selection))
            passed, rejected = execute("mixed", PACKET, alternate, "--plan", PLAN, PLAN_PIN,
                                       "--plan", plan, batch.digest(plan.read_bytes()),
                                       "--authorized-tape", tape, batch.digest(tape.read_bytes()))
            self.assertEqual((passed["strategy_id"], passed["status"], passed["rank"]),
                             ("btc.alternate", "PASS", 1))
            self.assertEqual((rejected["status"], rejected["reason"], rejected["rank"]),
                             ("NOT_PROVED", "invalid_native_tape", None))
            self.assertIsNone(rejected["source"])
            self.assertEqual(rejected["plan_source"], "invented-fixture")
            self.assertEqual(execute("wrong-plan", PACKET, "--plan", PLAN, "0"*64,
                                     "--fixture-tape", TAPE, PIN)[0]["reason"], "invalid_or_changed_plan")

    def test_rank(self):
        rows = [dict(status=status, scored_bars=n, net_units=units, strategy_id=name,
                     revision=1, compiler={"sha256": name})
                for name, status, n, units in [("b", "PASS", 1, 2), ("a", "PASS", 1, 2),
                                               ("c", "PASS", 1, 3), ("d", "NOT_PROVED", 1, 8),
                                               ("e", "FAIL", 1, 8), ("f", "PASS", 0, 8)]]
        result = batch.summarize(rows, True, False)["candidates"]
        self.assertEqual([(r["strategy_id"], r["rank"]) for r in result],
                         [("c", 1), ("a", 2), ("b", 3), ("d", None), ("e", None), ("f", None)])


RSS = b"""<rss><channel><copyright>local</copyright><item><title>Title</title>
<link>https://example.org/p</link><guid>id</guid><pubDate>today</pubDate></item></channel></rss>"""


class Feeds(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.state = Path(work.name) / "next"
        guard = patch.object(feeds, "pacing_file", return_value=self.state)
        guard.start()
        self.addCleanup(guard.stop)

    def test_shared_pacing(self):
        now, starts = [100], []

        def request(*args):
            starts.append(now[0])
            nested = list(feeds.collect(["q-fin.ST"]))
            self.assertEqual(nested[0]["reason"], "pacing_unavailable")
            return 200, "", RSS

        with patch.object(feeds, "time") as clock, patch.object(feeds, "bounded_read", request):
            clock.monotonic.side_effect = clock.time.side_effect = lambda: now[0]
            clock.sleep.side_effect = lambda seconds: now.__setitem__(0, now[0] + seconds)
            for _ in range(2):
                self.assertEqual(list(feeds.collect(["q-fin.TR"]))[0]["status"], "LEAD")
        self.assertEqual(starts, [100, 103])

    def test_loopback(self):
        replies = iter([(429, b"Too many requests secret=private"), (503, b"private"),
                        (200, RSS), (200, b"broken")])
        calls = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                calls.append(self.path)
                status, body = next(replies)
                self.send_response(status)
                self.send_header("Retry-After", "5")
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *args):
                pass

        now = [0]
        waits = []

        def sleep(seconds):
            waits.append(seconds)
            now[0] += seconds

        with http.server.HTTPServer(("127.0.0.1", 0), Handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            self.addCleanup(server.shutdown)
            log = io.StringIO()
            with (patch.object(http.client, "HTTPSConnection", lambda host, timeout:
                               http.client.HTTPConnection(*server.server_address, timeout=timeout)),
                  patch.object(feeds, "time") as clock, contextlib.redirect_stderr(log)):
                clock.monotonic.side_effect = clock.time.side_effect = lambda: now[0]
                clock.sleep.side_effect = sleep
                rows = list(feeds.collect(feeds.FEEDS))
            server.shutdown()
        self.assertEqual(len(calls), 4)
        self.assertEqual(waits[:2], [0, 5])
        self.assertGreaterEqual(waits[2], 6)
        self.assertGreaterEqual(waits[3], 3)
        self.assertNotIn("private", log.getvalue())
        self.assertIn("429 too many requests", log.getvalue())
        self.assertEqual(rows[0]["status"], "LEAD")
        self.assertEqual(rows[0]["source_id"], "id")
        self.assertEqual(rows[0]["published"], "today")
        self.assertEqual(rows[0]["rights"], "local")
        self.assertEqual(rows[1]["reason"], "invalid_feed")

    def test_limits(self):
        with patch.object(feeds, "bounded_read", return_value=(429, "3600", b"")) as request:
            self.assertEqual(list(feeds.collect(["q-fin.TR"]))[0]["status"], "NOT_PROVED")
            self.assertEqual(list(feeds.collect(["q-fin.ST"]))[0]["reason"], "retry_budget")
            request.assert_called_once()
        for status, body, reason in [(200, b"x" * (feeds.LIMIT+1), "oversized_feed"),
                                     (200, b"<!DOCTYPE rss>" + RSS, "invalid_feed"),
                                     (302, RSS, "http_error")]:
            self.state.write_text("0")
            with patch.object(feeds, "bounded_read", return_value=(status, "", body)) as request:
                self.assertEqual(list(feeds.collect(["q-fin.ST"]))[0]["reason"], reason)
                request.assert_called_once()
        with patch.object(feeds, "read", lambda *_: time.sleep(30)):
            with self.assertRaises(TimeoutError):
                feeds.bounded_read("stub", 0.05)


if __name__ == "__main__":
    unittest.main()
