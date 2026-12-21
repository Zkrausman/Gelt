import fcntl
import json
import os
import time
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.corpus import (NullOfflineAdapter, STAGES, advance, dedupe, discover,
                             fingerprints, funnel, open_db)
from research.corpus import sweep
from research.datalake.lake import digest


def atom(*ids):
    entries = "".join(f"<entry><id>https://arxiv.org/{aid}</id><title>Paper {i}</title>"
                      "<published>2025-01-02T03:04:05Z</published></entry>"
                      for i, aid in enumerate(ids))
    return f'<feed xmlns="http://www.w3.org/2005/Atom">{entries}</feed>'.encode()


class CorpusTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.path = self.root / "corpus.sqlite"
        self.db = open_db(self.path)
        self.addCleanup(self.db.close)

    def cli(self, *args):
        return subprocess.check_output([sys.executable, "-m", "research.corpus",
                                        "--db", self.path, *args])

    def test_cli(self):
        feed = self.root / "atom.xml"
        feed.write_bytes(atom("abs/2511.00665?v=1", "pdf/2511.00665v2.pdf", "abs/2206.00648"))
        for _ in range(2):
            self.cli("discover", "--feed-fixture", feed)
        self.cli("dedupe")
        path = self.root / "research_funnel.json"
        self.cli("export-funnel", "--out", path)
        self.assertEqual(path.read_bytes(), self.cli("status"))
        data = json.loads(path.read_bytes())
        self.assertEqual(data, dict(schema="gelt.research.funnel.v1", total_count=3,
                                   stage_counts={s: 3 if s == "discovered" else 0 for s in STAGES},
                                   duplicate_count=1, paid_llm_cost_usd="0", top_blockers=[]))
        self.assertEqual(sum(data["stage_counts"].values()), data["total_count"])
        self.assertTrue(all(type(v) is int and v >= 0 for v in data["stage_counts"].values()))
        self.assertEqual(self.db.execute("PRAGMA journal_mode").fetchone()[0], "wal")
        self.assertEqual(self.db.execute("PRAGMA user_version").fetchone()[0], 1)

    def test_strategy(self):
        packet = dict(symbol="BTC/USD", timeframe="1d", position="LONG",
                      kind="sma", fast=20, slow=100)
        keys = []
        for i, title in enumerate(("Moving averages", "Trend following", "Near clone")):
            key = discover(self.db, f"https://example.org/{i}", title)
            keys.append(key)
            advance(self.db, key, "screened")
            advance(self.db, key, "extracted")
            advance(self.db, key, "compiled", packet=dict(packet, strategy_id=i,
                                                         slow=101 if i == 2 else 100))
        dedupe(self.db)
        rows = self.db.execute("SELECT structural_fp, duplicate_of FROM papers ORDER BY rowid").fetchall()
        self.assertEqual(rows[0][0], rows[1][0])
        self.assertEqual(rows[1][1], keys[0])
        self.assertIsNone(rows[2][1])
        self.assertNotEqual(rows[2][0], rows[0][0])
        self.assertEqual(fingerprints(packet)[1], fingerprints(dict(packet, fast=21))[1])
        signals = [dict(kind="sma", n=20, m=100), dict(kind="momentum", n=30, m=0)]
        self.assertEqual(fingerprints(dict(packet, signals=signals)),
                         fingerprints(dict(packet, signals=signals[::-1])))
        with self.assertRaises(ValueError):
            fingerprints(dict(packet, fast=20.1))

    def test_rediscovery_enriches_doi_without_reset(self):
        key = discover(self.db, "https://example.org/a", "A")
        advance(self.db, key, "screened")
        for doi in ("10.1234/x", None, "10.1234/y"):
            self.assertEqual(discover(self.db, "https://example.org/a", "A", doi=doi), key)
        other = discover(self.db, "https://example.org/b", "B", doi="10.1234/x")
        dedupe(self.db)
        row = self.db.execute("SELECT doi, stage FROM papers WHERE paper_id=?", (key,)).fetchone()
        self.assertEqual(tuple(row), ("10.1234/x", "screened"))
        self.assertEqual(self.db.execute("SELECT duplicate_of FROM papers WHERE paper_id=?",
                                         (other,)).fetchone()[0], key)
        self.assertEqual(self.db.execute("SELECT count(*) FROM stage_events").fetchone()[0], 3)

    def test_transitive(self):
        first = discover(self.db, "https://example.org/1", "A", doi="doi:10.1/X")
        discover(self.db, "https://example.org/2", "B", content_sha256="f"*64)
        discover(self.db, "https://example.org/3", "C", doi="https://doi.org/10.1/x",
                 content_sha256="f"*64)
        dedupe(self.db)
        self.assertEqual([r[0] for r in self.db.execute("SELECT duplicate_of FROM papers ORDER BY rowid")],
                         [None, first, first])

    def test_audit(self):
        key = discover(self.db, "https://example.org/1", "A")
        with self.assertRaisesRegex(sqlite3.IntegrityError, "invalid stage"):
            advance(self.db, key, "qualified")
        with self.assertRaises(ValueError):
            advance(self.db, key, "rejected", blockers=["invented"])
        advance(self.db, key, "screened")
        advance(self.db, key, "not_representable", blockers=["Ma pair", "ma-pair", "daily_clock"])
        self.assertEqual(funnel(self.db)["top_blockers"], [
            dict(tag="daily_clock", count=1), dict(tag="ma_pair", count=1)])
        for sql in ("DELETE FROM stage_events", "UPDATE stage_events SET to_stage='qualified'"):
            with self.assertRaisesRegex(sqlite3.IntegrityError, "immutable"):
                self.db.execute(sql)
        self.assertEqual(self.db.execute("SELECT count(*) FROM stage_events").fetchone()[0], 3)

    def test_trace(self):
        line = Path("research/intake/paper-daily.jsonl").read_bytes().splitlines(keepends=True)[0]
        output = json.loads(line)["final_output_or_not_representable"]
        key = discover(self.db, output["source_url"], "Daily", content_sha256=output["pdf_sha256"])
        advance(self.db, key, "screened")
        advance(self.db, key, "extracted")
        advance(self.db, key, "compiled", trace_line=line)
        row = self.db.execute("SELECT trace_sha256, claim_check, structural_fp FROM papers").fetchone()
        self.assertEqual(tuple(row), (digest(line), "UNVERIFIABLE", fingerprints(output)[0]))

    def test_trace_identity_mismatch_leaves_stage_unchanged(self):
        line = Path("research/intake/paper-daily.jsonl").read_bytes().splitlines(keepends=True)[0]
        output = json.loads(line)["final_output_or_not_representable"]
        for url, sha in (("https://example.org/b", None), (output["source_url"], "0"*64)):
            key = discover(self.db, url, "Other", content_sha256=sha)
            advance(self.db, key, "screened")
            advance(self.db, key, "extracted")
            with self.assertRaisesRegex(ValueError, "trace source mismatch"):
                advance(self.db, key, "compiled", trace_line=line)
            row = self.db.execute("""SELECT stage, trace_sha256, claim_check, structural_fp
                                     FROM papers WHERE paper_id=?""", (key,)).fetchone()
            self.assertEqual(tuple(row), ("extracted", None, None, None))
            self.assertEqual(self.db.execute("SELECT count(*) FROM stage_events WHERE paper_id=?",
                                             (key,)).fetchone()[0], 3)

    def test_hourly_intake_and_error(self):
        packets = [json.loads(Path(f"research/intake/{name}.json").read_bytes())
                   for name in ("momentum", "roc")]
        a, b = map(fingerprints, packets)
        self.assertNotEqual(a[0], b[0])
        self.assertEqual(a[1], b[1])
        key = discover(self.db, "https://example.org/test", "Hourly")
        line = b'{"claim_check_result":{"result":"UNVERIFIABLE"},"compiler_or_verifier_error":"private"}'
        advance(self.db, key, "rejected", trace_line=line)
        self.assertEqual(self.db.execute("SELECT last_error_class FROM papers").fetchone()[0],
                         "upstream_error")
        for bad in ("", "2025-01-01", "2025-01-01T01:00:00+01:00"):
            with self.assertRaises(ValueError):
                discover(self.db, "https://example.org/test", "Hourly", published_utc=bad)

    def test_adapter(self):
        adapter = NullOfflineAdapter()
        self.assertEqual(adapter.extract({}).status, "QUEUED_FOR_CLOUD_AGENT")
        for prompt in ("maximize SHARPE", "pick windows for higher returns"):
            with self.assertRaises(ValueError):
                adapter.extract(dict(prompt=prompt))

    def test_paging(self):
        state = self.root / "pace"
        times, clock = [], [100.]
        replies = iter([(429, "9", b"secret"), TimeoutError(), (500, "", b""),
                        (200, "", atom("abs/2511.00665")), (200, "", atom("abs/2206.00648"))])

        def read(start, size, timeout):
            with state.open() as second, self.assertRaises(BlockingIOError):
                fcntl.flock(second, fcntl.LOCK_EX | fcntl.LOCK_NB)
            times.append((start, clock[0]))
            response = next(replies)
            if isinstance(response, Exception):
                raise response
            return response

        with (patch.object(sweep, "PAGE", 1), patch.object(sweep, "request", read),
              patch.object(sweep.feeds, "pacing_file", return_value=state),
              patch.object(sweep.time, "time", lambda: clock[0]),
              patch.object(sweep.time, "monotonic", lambda: clock[0]),
              patch.object(sweep.time, "sleep", lambda n: clock.__setitem__(0, clock[0]+n)),
              patch.object(sweep.random, "uniform", return_value=0), self.assertLogs() as logs):
            self.assertFalse(sweep.sweep(self.db, 3))
        self.assertEqual(times, [(0, 100), (0, 109), (0, 115), (1, 127), (2, 130)])
        self.assertEqual(funnel(self.db)["total_count"], 2)
        self.assertIn("unreachable", str(logs.output))
        self.assertNotIn("secret", str(logs.output))

    def test_deadline_reaps_stuck_connection_and_releases_lock(self):
        state = self.root / "pace"
        marker = self.root / "worker"

        def stuck(*args, **kwargs):
            marker.write_text(str(os.getpid()))
            time.sleep(4)
            raise TimeoutError

        with (patch.object(sweep.feeds, "pacing_file", return_value=state),
              patch.object(sweep.feeds, "BUDGET", 0.3),
              patch.object(sweep.http.client, "HTTPSConnection") as connection,
              self.assertLogs() as logs):
            connection.return_value.request.side_effect = stuck
            started = time.monotonic()
            self.assertFalse(sweep.sweep(self.db, 1))
            self.assertLess(time.monotonic() - started, 2)
            pid = int(marker.read_text())
            self.assertNotEqual(pid, os.getpid())
            with self.assertRaises(ChildProcessError):
                os.waitpid(pid, os.WNOHANG)
            with state.open() as lock:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self.assertIn("timeout", str(logs.output))
            self.assertGreater(float(state.read_text()), time.time())
            state.write_text("0")  # simulate elapsed cooldown in this private fixture
            connection.return_value.request.side_effect = None
            response = connection.return_value.getresponse.return_value.__enter__.return_value
            response.status = 200
            response.getheader.return_value = ""
            response.read.return_value = atom("abs/2511.00665")
            self.assertTrue(sweep.sweep(self.db, 1))
            self.assertEqual(funnel(self.db)["total_count"], 1)

    def test_stalled_error_body_preserves_pacing_headers(self):
        for status in (429, 503):
            with (self.subTest(status=status),
                  patch.object(sweep.http.client, "HTTPSConnection") as connection):
                response = connection.return_value.getresponse.return_value.__enter__.return_value
                response.status = status
                response.getheader.return_value = "120"
                response.read.side_effect = lambda _: time.sleep(4)
                self.assertEqual(sweep.request(50, 10, 0.3), (status, "120", b""))

    def test_defer_and_fail_fast(self):
        state = self.root / "pace"
        with (patch.object(sweep.feeds, "pacing_file", return_value=state),
              patch.object(sweep, "request", return_value=(503, "120", b"")) as request,
              self.assertLogs()):
            self.assertFalse(sweep.sweep(self.db, 100))
            self.assertFalse(sweep.sweep(self.db, 1))
            request.assert_called_once()
            state.write_text("0")
            request.return_value = (403, "", b"")
            with self.assertRaisesRegex(ValueError, "non-retryable"):
                sweep.sweep(self.db, 100)
            self.assertEqual(request.call_count, 2)
