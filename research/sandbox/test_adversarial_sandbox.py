"""Offline input validation and static finding classification only."""
import ast
import json
from pathlib import Path
import tempfile
import unittest

from research.sandbox.__main__ import main
from research.sandbox.review import Review


class IncompleteReview(unittest.TestCase):
    def check_incomplete(self, filename, content, kind, cell=None):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "fixture"
            root.mkdir()
            (root / filename).write_text(content, encoding="utf-8")
            output = root.parent / "report.json"
            code = main(["--root", str(root), "--out", str(output),
                         "--trace-sha256", "a" * 64, "--as-of", "2024-01-01T00:00:00Z"])
            self.assertEqual(code, 1)
            report = json.loads(output.read_bytes())
            self.assertIs(report["complete"], False)
            self.assertEqual(report["evidence"], "static_hypotheses_only")
            file, = report["files"]
            self.assertEqual(file["path"], filename)
            self.assertIn(dict(kind=kind, cell=cell, line=None), file["findings"])

    def test_ordinary_syntax_error(self):
        self.check_incomplete("notes.py", "total =\n", "unparsed_source")

    def test_malformed_notebook(self):
        for content in ('{"cells":', '{"cells":{}}', '{"cells":[],"cells":[]}',
                        '{"cells":[{"cell_type":"code","source":[7]}]}'):
            with self.subTest(content=content):
                self.check_incomplete("notes.ipynb", content, "invalid_document")

    def test_notebook_syntax_location(self):
        cells = [dict(cell_type="markdown", source="Notes"),
                 dict(cell_type="code", source=["total =\n"])]
        self.check_incomplete("notes.ipynb", json.dumps(dict(cells=cells)),
                              "unparsed_source", cell=2)

    def test_static_name_metadata(self):
        # Detached nodes only. No source, arguments, compilation or execution.
        for label in ("open", "eval", "exec", "fixture_label"):
            with self.subTest(label=label):
                review = Review()
                node = ast.Call(func=ast.Name(id=label, ctx=ast.Load()), args=[],
                                keywords=[], lineno=4, col_offset=0)
                review.inspect([node], cell=2)
                expected = [] if label == "fixture_label" else [
                    dict(kind="unsafe_call", cell=2, line=4)]
                self.assertEqual(review.findings, expected)
