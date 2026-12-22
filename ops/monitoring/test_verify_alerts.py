"""Offline checks using the committed example and in-memory mutations."""
import contextlib
import io
import unittest
from unittest.mock import patch

from ops.monitoring import verify_alerts as alerts


class AlertTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.rules = alerts.RULES.read_text(encoding="utf-8")
        cls.source = alerts.EXPORTER.read_text(encoding="utf-8")

    def test_example(self):
        self.assertEqual(alerts.verify(self.rules, self.source),
                         "OK: 9 alerts, 8 referenced Gelt metrics, 8 emitted")
        self.assertEqual(alerts.emitted(self.source), {
            "gelt_tier3_locked", "gelt_circuit_breaker_open", "gelt_feed_gap_total",
            "gelt_book_equity_usd", "gelt_bar_lag_seconds", "gelt_book_drawdown_bps",
            "gelt_notify_failures_total", "gelt_lifecycle_transitions_total",
        })

    def test_every_reference_checked(self):
        for name in alerts.emitted(self.source):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "metric missing"):
                alerts.verify(self.rules.replace(name, name + "_typo"), self.source)
        with self.assertRaisesRegex(ValueError, "metric missing"):
            alerts.verify(self.rules.replace("gelt_feed_gap_total", "gelt_feed_gap"), self.source)

    def test_metadata_comments_and_strings_are_not_samples(self):
        write = next(line for line in self.source.splitlines() if '"gelt_feed_gap_total{' in line)
        for decoy in ['// ' + write, '/*\n' + write + '\n*/', '_ = `\n' + write + '\n`']:
            expected = "unsupported sample" if decoy.startswith("_ =") else "metric missing"
            with self.assertRaisesRegex(ValueError, expected):
                alerts.verify(self.rules, self.source.replace(write, decoy))

    def test_unreachable_write_rejected(self):
        write = next(line for line in self.source.splitlines() if '"gelt_feed_gap_total{' in line)
        unreachable = '\tif false {\n' + write + '\n\t}'
        with self.assertRaisesRegex(ValueError, "unsupported sample"):
            alerts.verify(self.rules, self.source.replace(write, unreachable))

    def test_severity_per_rule(self):
        label = '        labels: {severity: critical}\n'
        for replacement in ['', label.replace('critical', 'urgent'), label + label]:
            with self.assertRaises(ValueError):
                alerts.verify(self.rules.replace(label, replacement, 1), self.source)

    def test_unsupported_syntax(self):
        for rules in ['', self.rules + '# comment\n', self.rules.replace('expr: ', 'expr: |\n          ', 1),
                      self.rules.replace(' > 3900', ' > 3900 or gelt_unknown')]:
            with self.assertRaises(ValueError):
                alerts.verify(rules, self.source)
        with self.assertRaisesRegex(ValueError, "unsupported sample"):
            alerts.emitted(self.source.replace('"gelt_tier3_locked 1\\n# EOF\\n"', 'dynamic'))

    def test_sensitive_input_rejected_without_echo(self):
        for marker in ['https://unit.invalid', 'token=synthetic', 'Bearer fixture',
                       'unit.invalid:1234', 'opaqueSyntheticValue']:
            for rules in [self.rules.replace('Feed gap detected.', marker),
                          self.rules + '# ' + marker + '\n']:
                output = io.StringIO()
                with patch.object(alerts, "RULES") as file, contextlib.redirect_stderr(output), \
                        contextlib.redirect_stdout(output):
                    file.read_text.return_value = rules
                    self.assertEqual(alerts.main(), 1)
                self.assertIn("ERROR:", output.getvalue())
                self.assertNotIn(marker, output.getvalue())


if __name__ == "__main__":
    unittest.main()
