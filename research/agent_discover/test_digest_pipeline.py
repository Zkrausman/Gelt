"""Synthetic digest intake through the operator, with no scoring or I/O adapters."""
from contextlib import redirect_stdout
from io import BytesIO, StringIO, TextIOWrapper
import os
from pathlib import Path
import socket
import stat
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.agent_discover import __main__ as cli, digest_pipeline as pipeline
from research.agent_discover.test_intake_cards import card, etf, variant
from research.factory import generator
from research.factory.ledger import decode, digest, encode, identity


class Digest(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "getaddrinfo", "create_connection"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("network")))
        for module, name in ((cli, "header"), (cli, "handoff"), (cli, "local"), (cli.factory, "run")):
            self.enterContext(patch.object(module, name, side_effect=AssertionError(name)))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.out = self.root / "window"

    def invoke(self, raw=b"", *, out=None, args=None, code=0):
        argv = args if args is not None else ["--ingest-digest", "--out", str(out or self.out)]
        buf = StringIO()
        with patch.object(sys, "stdin", TextIOWrapper(BytesIO(raw))), redirect_stdout(buf):
            actual = cli.main(argv)
        self.assertEqual(actual, code, buf.getvalue())
        receipt = decode(buf.getvalue().encode())
        self.assertEqual(receipt["status"], "NOT_QUALIFIED")
        self.assertIs(receipt["holdout_materialized"], False)
        self.assertIs(receipt["tier3_locked"], True)
        self.assertEqual(receipt["emitted"], 0)
        if code:
            self.assertEqual(receipt["screening"], "BLOCKED")
            self.assertNotIn(str(self.root), buf.getvalue())
        return receipt

    def contents(self, out, receipt):
        pin = receipt["proposals_sha256"]
        target = out / pin
        self.assertEqual(list(out.iterdir()), [target])
        for folder in (out, target):
            self.assertEqual(stat.S_IMODE(folder.stat().st_mode), 0o700)
        for child in target.iterdir():
            self.assertFalse(child.is_symlink())
            self.assertEqual(stat.S_IMODE(child.stat().st_mode), 0o600)
        self.assertEqual((target / "receipt.json").read_bytes(), encode(receipt))
        queue = (target / "proposals.json").read_bytes()
        self.assertEqual(digest(queue), pin)
        self.assertEqual(encode(decode(queue)), queue)
        return target, decode(queue)

    def test_complete_window_roundtrips_through_factory(self):
        cards = [variant(window=30), card(), variant(window=24)]
        source = self.root / "digest.json"
        raw = encode(dict(cards=cards))
        source.write_bytes(raw)
        with patch.object(pipeline.intake_cards, "validate",
                          wraps=pipeline.intake_cards.validate) as validate:
            receipt = self.invoke(args=["--ingest-digest", str(source), "--out", str(self.out)])
            self.assertEqual(validate.call_count, 3)
        self.assertEqual(source.read_bytes(), raw)
        target, queue = self.contents(self.out, receipt)
        self.assertEqual(receipt["proposal_ids"], sorted(identity(c["packet"]) for c in cards))
        self.assertEqual(receipt["missing"], 0)
        self.assertEqual(queue["status"], "NOT_QUALIFIED")
        self.assertIs(queue["holdout_materialized"], False)
        lines = target / "proposals.jsonl"
        self.assertEqual(receipt["factory_input_sha256"], digest(lines.read_bytes()))
        self.assertEqual(lines.read_bytes(), b"".join(map(encode, queue["proposals"])))
        candidates, gaps, trials = generator.intake(lines, None, 3)
        self.assertEqual((gaps, trials), ([], 3))
        self.assertEqual([c["sha256"] for c in candidates], receipt["proposal_ids"])
        self.assertEqual([c["packet_sha256"] for c in queue["evidence"]], receipt["proposal_ids"])
        other = self.root / "other"
        again = self.invoke(encode(cards[::-1]), out=other)
        self.assertEqual(again, receipt)
        self.assertEqual(self.contents(other, again)[1], queue)

    def test_unsupported_cards_count_but_cannot_be_scored(self):
        cards = [card(), etf(), variant(window=24, stop="unsupported_stop")]
        receipt = self.invoke(encode(cards))
        self.assertEqual((receipt["cards"], receipt["missing"]), (3, 2))
        target, queue = self.contents(self.out, receipt)
        candidates, gaps, trials = generator.intake(target / "proposals.jsonl", None, 3)
        self.assertEqual((len(candidates), len(gaps), trials), (1, 2, 3))
        self.assertEqual(sorted(k for row in gaps for k in row["missing"]),
                         ["etf_universe", "synthetic_spread", "unsupported_stop"])
        self.assertEqual(len(queue["proposals"]), 3)

    def test_short_windows_are_never_padded(self):
        for n in (1, 2):
            out = self.root / str(n)
            receipt = self.invoke(encode([card(), etf()][:n]), out=out)
            target, queue = self.contents(out, receipt)
            self.assertIsNone(receipt["factory_input_sha256"])
            self.assertEqual(len(queue["proposals"]), n)
            self.assertEqual({p.name for p in target.iterdir()}, {"receipt.json", "proposals.json"})
        a = self.invoke(encode([card()]), out=self.root / "a")
        b = self.invoke(encode([card(entry_cents=15001)]), out=self.root / "b")
        self.assertNotEqual(a["proposals_sha256"], b["proposals_sha256"])

    def test_strict_json_window_and_input_bound(self):
        for raw in (b"", b"[]", encode(card()), encode([None]), encode([card()] * 4),
                    encode([card(), variant(window=24), variant(window=25), variant(window=26)]),
                    encode(dict(cards=[card()], command="run")), encode(card()) + encode(etf()),
                    b'{"cards":[],"cards":' + encode([card()]) + b'}',
                    b'["\xff"]', b"[NaN]", b"[" * 2000, b'[{"a":1.1}]',
                    b" " * pipeline.LIMIT + encode([card()])):
            with self.subTest(size=len(raw)):
                self.invoke(raw, code=2)
                self.assertFalse(self.out.exists())
        row = encode([card()])
        self.invoke(row.ljust(pipeline.LIMIT))
        path = self.root / "oversize"
        path.write_bytes(row.ljust(pipeline.LIMIT + 1))
        self.invoke(args=["--ingest-digest", str(path), "--out", str(self.root / "other")], code=2)
        self.assertFalse((self.root / "other").exists())

    def test_cutoff_economics_and_citations_fail_as_a_unit(self):
        for bad in (card(as_of="2025-09-11"), etf(as_of="2025-09-12"),
                    card(rationale="as of 2025/09/11"), card(entry_cents=14999),
                    etf(entry_cents=9999), etf(turnover_year=61), card(turnover_year=31),
                    card(turnover_year=True), card(gross_bps=229, net_bps_2x=149),
                    card(net_bps_2x=151), etf(gross_bps=20, net_bps_2x=0),
                    card(citations=[]), card(citations=["http://example.org"]),
                    card(citations=["https://a@example.org"]),
                    card(citations=["https://example.org/%32%30%32%35-09-11"]),
                    card(requires=["pullback_etf"]), variant(feature="crypto_donchian_80_30"),
                    variant(feature="macro6_lowvol_hyst5"), variant(feature="donchian", window=55)):
            with self.subTest(bad=bad):
                self.invoke(encode([variant(window=28), bad]), code=2)
                self.assertFalse(self.out.exists())

    def test_duplicate_normalized_packets_including_gaps(self):
        for a, b in ((card(), card(entry_cents=15500, rationale="Changed provenance.")),
                     (card(), card(requires=["new_primitive"])),
                     (etf(), dict(etf(), packet=dict(etf()["packet"], symbols=["GLD", "TLT"])))):
            self.invoke(encode([a, b]), code=2)
            self.assertFalse(self.out.exists())

    def test_no_second_window_or_overwrite(self):
        receipt = self.invoke(encode([card()]))
        target, _ = self.contents(self.out, receipt)
        before = {p: p.read_bytes() for p in target.iterdir()}
        for rows in ([card()], [variant(window=28)], [etf()]):
            self.invoke(encode(rows), code=2)
        self.assertEqual(before, {p: p.read_bytes() for p in target.iterdir()})
        self.assertEqual(list(self.out.iterdir()), [target])

    def test_reject_unsafe_paths_and_mixed_dispatch(self):
        private = self.root / "private"
        private.mkdir(mode=0o700)
        self.out.symlink_to(private, target_is_directory=True)
        public = self.root / "public"
        public.mkdir()
        public.chmod(0o755)
        for path in (self.out, self.out / "nested", public, Path("relative"), private / ".." / "new"):
            self.invoke(encode([card()]), out=path, code=2)
        self.assertEqual(list(private.iterdir()), [])
        base = ["--ingest-digest", "--out", str(self.root / "another")]
        for extra in (["run"], ["--local"], ["--lake", str(private)], ["--out", str(private)],
                      ["--ingest-digest"], ["--state", str(private)]):
            self.invoke(encode([card()]), args=base + extra, code=2)
        self.assertFalse((self.root / "another").exists())

    def test_failed_publication_never_exposes_a_final_queue(self):
        raw = encode([card(), etf(), variant(window=24)])
        _, receipt = pipeline.prepare(raw)
        with patch.object(os, "rename", side_effect=OSError("interrupted")):
            self.invoke(raw, code=2)
        self.assertFalse((self.out / receipt["proposals_sha256"]).exists())
        self.invoke(raw, code=2)
        self.assertEqual(list(self.out.iterdir()), [self.out / ".pending"])
