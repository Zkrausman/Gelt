"""Controlled, inert source strings. The CLI runs here in the trusted process."""
import contextlib
import io
import json
import os
from pathlib import Path
import tempfile
import unittest

from research.datalake import lake
from research.sandbox import analyze, MAX_FILE
from research.sandbox.__main__ import main

LINE = Path("research/intake/paper-daily.jsonl").read_bytes().splitlines(keepends=True)[0]
TRACE = lake.digest(LINE)
STAMP = "2026-01-02T00:00:00Z"


class Sandbox(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name) / "repo"
        self.root.mkdir()
        self.out = self.root.parent / "report.json"

    def cli(self, expected=0, output=None):
        status = main(["--root", str(self.root), "--trace-sha256", TRACE,
                       "--as-of", STAMP, "--out", str(output or self.out)])
        self.assertEqual(status, expected)
        return json.loads(self.out.read_bytes())

    def test_inert_marker_and_exact_trace(self):
        marker = self.root / "marker"
        source = f"open({str(marker)!r}, 'w').close()\n"
        (self.root / "top.py").write_text(source)
        cells = [dict(cell_type="markdown", source="ignored"),
                 dict(cell_type="code", source=[source, "x = price.shift(-2)\n"])]
        (self.root / "notebook.ipynb").write_bytes(lake.encode(dict(cells=cells)))
        report = self.cli()
        first = self.out.read_bytes()
        self.cli()
        self.assertEqual(first, self.out.read_bytes())
        self.assertFalse(marker.exists())
        self.assertEqual(report["trace_sha256"], TRACE)
        self.assertNotEqual(TRACE, lake.digest(LINE.rstrip()))
        self.assertTrue(report["complete"])
        notebook, script = report["files"]
        for file in (notebook, script):
            self.assertIn("unsafe_call", {f["kind"] for f in file["findings"]})
        self.assertIn(dict(kind="future_shift", cell=2, line=2), notebook["findings"])

    def test_research_patterns(self):
        (self.root / "rules.py").write_text("""
import os as system_api
import subprocess as process
from os import system as invoke
W = 20
text.split()
x = scaler.fit_transform(all_data)
z = (prices - prices.mean()) / prices.std()
train, test = train_test_split(z)
x = prices.shift(periods=-W)
a = prices.iloc[-2:, i+1]
future = prices[i+1:i+5]
for window in range(5, 50):
    score(window)
leverage = 3
short = True
instrument = 'futures'
margin = 1
position = -1
system_api.system()
invoke()
process.run()
open()
eval()
exec()
fast = prices.rolling(W).mean()
slow = prices.ewm(span=100).mean()
strength = ta.RSI(prices, timeperiod=14)
trail = atr(period=21)
""")
        file, = self.cli()["files"]
        kinds = [f["kind"] for f in file["findings"]]
        self.assertEqual(kinds.count("unsafe_call"), 6)
        self.assertEqual(kinds.count("exposure"), 5)
        self.assertTrue({"possible_full_sample_fit_transform", "possible_full_sample_mean",
                         "possible_full_sample_std", "future_shift", "negative_index",
                         "future_index", "parameter_grid", "missing_fee", "missing_slippage"}
                        <= set(kinds))
        self.assertEqual([(h["window"], h["v4"], h["v5"]) for h in file["hints"]],
                         [(20, "sma", "sma_cross"), (100, "ema_cross", "ema_cross"),
                          (14, "rsi14", "rsi14"), (21, None, "atr_breakout")])

    def test_transform_in_split_arguments(self):
        for source, line in (
            ("train, test = train_test_split(scaler.fit_transform(all_data))", 1),
            ("train, test = train_test_split(\n    scaler.fit_transform(all_data),\n    y)", 2),
        ):
            with self.subTest(source=source):
                (self.root / "split.py").write_text(source + "\nmodel.fit(train)\n")
                file, = self.cli()["files"]
                findings = [f for f in file["findings"] if f["kind"].startswith("possible_full_sample")]
                self.assertEqual(findings, [dict(cell=None, line=line, kind="possible_full_sample_fit_transform")])

    def test_notebook_order_and_costs(self):
        cells = [dict(cell_type="code", source="W=14\ntrain, test = train_test_split(df)"),
                 dict(cell_type="code", source="model.fit(train)\nrsi(W)\n"
                      "run(fee_bps=25, slippage=5)\nx.shift(1)")]
        (self.root / "rules.ipynb").write_bytes(lake.encode(dict(cells=cells)))
        file, = self.cli()["files"]
        self.assertEqual(file["findings"], [])
        self.assertEqual(file["hints"][0]["window"], 14)
        self.assertEqual(file["hints"][0]["cell"], 2)

    def test_incomplete_is_visible(self):
        (self.root / "bad.py").write_bytes(b"\xff")
        (self.root / "magic.ipynb").write_text('{"cells":[{"cell_type":"code","source":"%time x"}]}')
        (self.root / "nested.py").write_text("(" * 65 + "0" + ")" * 65)
        (self.root / "chain.py").write_text("-" * 2000 + "1")
        (self.root / "other.ipynb").write_text('{"cells":[],"cells":[]}')
        report = self.cli(1)
        self.assertFalse(report["complete"])
        for file in report["files"]:
            self.assertIn(file["findings"][0]["kind"], {"invalid_document", "unparsed_source"})

    def test_scope_and_limits(self):
        external = self.root.parent / "external.py"
        external.write_text("price.shift(-1)")
        target = self.root / "entry.py"
        for create in (lambda: target.symlink_to(external), lambda: os.link(external, target),
                       lambda: os.mkfifo(target), lambda: target.write_bytes(b" " * (MAX_FILE+1))):
            create()
            with self.assertRaises(ValueError):
                analyze(self.root, TRACE, STAMP)
            target.unlink()
        link = self.root.parent / "repo-link"
        link.symlink_to(self.root)
        with self.assertRaises(OSError):
            analyze(link, TRACE, STAMP)
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
            self.cli(output=self.root / "report.json")
        self.assertFalse((self.root / "report.json").exists())
        for digest, stamp in (("x", STAMP), (TRACE, "2026-01-02"), (TRACE, STAMP[:-1]+"+00:00")):
            with self.assertRaises(ValueError):
                analyze(self.root, digest, stamp)
