"""Synthetic corpus identities, trace records and offline pagination."""
import json
from pathlib import Path
import socket
import tempfile
import unittest
from unittest.mock import patch

from research import corpus
from research.corpus import sweep


def setUpModule():
    # Also enforce offline operation when run outside the isolated test runner.
    for name in ("socket", "create_connection", "getaddrinfo"):
        guard = patch.object(socket, name, side_effect=AssertionError("offline tests only"))
        guard.start()
        unittest.addModuleCleanup(guard.stop)


class CorpusEdges(unittest.TestCase):
    def setUp(self):
        self.db = corpus.open_db(":memory:")
        self.addCleanup(self.db.close)

    def test_same_id_and_title_collisions(self):
        first = corpus.discover(self.db, "https://arxiv.org/abs/9913.00001v2", "Shared")
        again = corpus.discover(self.db, "https://arxiv.org/abs/9913.00001v2", "Renamed")
        self.assertEqual(first, again)
        older = corpus.discover(self.db, "https://arxiv.org/pdf/9913.00001v1.pdf", "Other")
        unrelated = corpus.discover(self.db, "https://fixture.invalid/item", "Shared")
        for _ in range(2):
            corpus.dedupe(self.db)
            records = self.db.execute("SELECT paper_id, duplicate_of FROM papers ORDER BY rowid")
            self.assertEqual([tuple(row) for row in records],
                             [(first, None), (older, first), (unrelated, None)])
            self.assertEqual(corpus.funnel(self.db)["duplicate_count"], 1)

    def test_malformed_jsonl_preserves_stage_and_audit(self):
        key = corpus.discover(self.db, "https://fixture.invalid/record", "Example")
        for line, error in [(b'{"claim_check_result":\n', json.JSONDecodeError),
                            (b'{}\n', KeyError),
                            (b'{"claim_check_result":{"result":"unknown"}}\n', ValueError)]:
            with self.subTest(line=line), self.assertRaises(error):
                corpus.advance(self.db, key, "screened", trace_line=line)
            row = self.db.execute("SELECT stage, trace_sha256, claim_check FROM papers").fetchone()
            self.assertEqual(tuple(row), ("discovered", None, None))
            self.assertEqual(self.db.execute("SELECT count(*) FROM stage_events").fetchone()[0], 1)

    def test_empty_page_stops_sweep(self):
        empty = b'<feed xmlns="http://www.w3.org/2005/Atom"/>'
        with tempfile.TemporaryDirectory() as tmp, \
                patch.object(sweep.feeds, "pacing_file", return_value=Path(tmp) / "pace"), \
                patch.object(sweep, "page", return_value=empty) as page:
            self.assertIs(sweep.sweep(self.db, sweep.PAGE + 1), True)
            page.assert_called_once()
        self.assertEqual(corpus.funnel(self.db)["total_count"], 0)

    def test_blocker_order_breaks_count_ties_by_name(self):
        for i, tags in enumerate([["rsi14", "ma_pair"], ["daily_clock", "rsi14"]]):
            key = corpus.discover(self.db, f"https://fixture.invalid/{i}", "Shared")
            corpus.advance(self.db, key, "rejected", blockers=tags)
        expected = [dict(tag="rsi14", count=2), dict(tag="daily_clock", count=1),
                    dict(tag="ma_pair", count=1)]
        self.assertEqual(corpus.funnel(self.db)["top_blockers"], expected)
