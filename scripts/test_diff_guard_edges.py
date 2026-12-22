"""Pure helper checks on inert, synthetic text. No Git or Go invocations."""
import unittest

from scripts import diff_guard


class DiffGuardEdges(unittest.TestCase):
    def test_unchanged_selector_outside_added_lines(self):
        source = b"first\nt.SkipNow()\nlast\n"
        self.assertFalse(diff_guard.added_skip(source, b"@@ -1,0 +1 @@\n@@ -3,0 +3 @@\n"))
        self.assertFalse(diff_guard.added_skip(source, b"@@ -2 +2,0 @@\n"))
        self.assertTrue(diff_guard.added_skip(source, b"@@ -2 +2 @@\n"))

    def test_selector_spans_context_boundary(self):
        source = b"first\nt.\n  Skipf(message)\nlast\n"
        for line in (2, 3):
            with self.subTest(line=line):
                self.assertTrue(diff_guard.added_skip(source, f"@@ -1 +{line},1 @@\n".encode()))
        self.assertFalse(diff_guard.added_skip(b"t.Skipper()\n", b"@@ -1 +1 @@\n"))

    def test_status_body_classification(self):
        prefix = b"func fixture() {\nif reply.StatusCode >= 300 { "
        suffix = b" }\n}\n"
        for body, discard in ((b"return err", False), (b"io.Copy(io.Discard, reply.Body)", True)):
            with self.subTest(body=body):
                self.assertEqual(diff_guard.dropped(prefix + body + suffix),
                                 {("fixture() ", "reply", discard): 1})
        self.assertFalse(diff_guard.dropped(prefix + b"record(reply.Body); return err" + suffix))
        self.assertFalse(diff_guard.dropped(b""))
