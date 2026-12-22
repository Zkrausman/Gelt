from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

GUARD = Path(__file__).with_name("diff_guard.py").resolve()
LIVE = "https://" + "api" + ".alpaca.markets"
SKIPPED_TEST = 'package demo\nfunc TestCase(t *testing.T) { t.Skip("fixture") }\n'
MOD = "module demo\nrequire example.org/old v1.0.0\n"


class Guard(unittest.TestCase):
    def setUp(self):
        # A linked-worktree build can export Git paths pointing outside the fixture.
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.git("init", "-q")
        self.commit({"a_test.go": "package demo", "go.mod": MOD, "note": "typo"})

    def git(self, *args):
        return subprocess.check_output(["git", "-c", "user.name=Fixture",
                                        "-c", "user.email=test@example.org", *args],
                                       cwd=self.root, env=self.env).decode().strip()

    def commit(self, changes):
        for name, content in changes.items():
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            if content is None:
                path.unlink()
            else:
                path.write_text(content)
        self.git("add", "-A")
        self.git("commit", "-qm", "fixture")
        return self.git("rev-parse", "HEAD")

    def verify(self, changes, rule=None):
        head = self.commit(changes)
        run = subprocess.run(["python3", GUARD, head+"^", head], cwd=self.root, env=self.env,
                             capture_output=True, text=True)
        self.assertEqual(run.returncode, int(bool(rule)), run.stderr + run.stdout)
        if rule:
            self.assertIn(json.dumps(rule), run.stdout)

    def test_intact_test_relocations(self):
        files = {"case_test.go": "package demo\nfunc TestCase(t *testing.T) {}\n",
                 "test_left.py": "def test_left(): pass\n",
                 "right_test.py": "def test_right(): pass\n",
                 "unit.test.mjs": "test('one', () => {})\n",
                 "unit.spec.ts": "it('two', () => {})\n"}
        self.commit(files)
        changes = dict.fromkeys(files)
        changes.update({"test/moved cases/" + name: text for name, text in files.items()})
        self.verify(changes)

    def test_deleted_test_file(self):
        self.commit({"test_sample.py": "def test_sample(): pass\n"})
        self.verify({"test_sample.py": None}, "delete")

    def test_changed_test_relocations(self):
        for kind in ("Test", "Benchmark", "Fuzz"):
            with self.subTest(kind=kind):
                src, dst = kind + "_test.go", "test/" + kind + "_test.go"
                keep = "package demo\nfunc TestKeep(t *testing.T) {}\n"
                self.commit({src: keep + f"func {kind}Case(x *testing.{kind[0]}) {{}}\n"})
                self.verify({src: None, dst: keep}, "delete")
        self.commit({"test_original.py": "def test_one(): pass\ndef test_two(): pass\n"})
        self.verify({"test_original.py": None, "test/new_test.py": "def test_one(): pass\n"}, "delete")

    def test_changed_body_same_name(self):
        self.commit({"sample.spec.mjs": "it('one', () => check())\n"})
        self.verify({"sample.spec.mjs": None, "test/sample.spec.mjs": "it('one', () => {})\n"}, "delete")

    def test_invalid_test_destinations(self):
        for dst in ("test/plain.go", "test/wrong_test.py", "test/_ignored_test.go", "testdata/unit_test.go",
                    "test/unit_windows_test.go", "test/unit_arm64_test.go"):
            with self.subTest(dst=dst):
                self.commit({"unit_test.go": "package demo\n"})
                self.verify({"unit_test.go": None, dst: "package demo\n"}, "delete")

    def test_matching_go_platform(self):
        text = "package demo\n"
        self.commit({"case_linux_amd64_test.go": text})
        self.verify({"case_linux_amd64_test.go": None, "test/new_linux_amd64_test.go": text})
        self.verify({"test/new_linux_amd64_test.go": None, "test/new_windows_amd64_test.go": text}, "delete")

    def test_ambiguous_relocation(self):
        text = "package demo\n"
        self.commit({"one_test.go": text, "two_test.go": text})
        self.verify({"one_test.go": None, "two_test.go": None, "test/one_test.go": text}, "delete")
        self.verify({"test/one_test.go": None, "left_test.go": text, "right_test.go": text}, "delete")

    def test_intact_relocation_preserves_existing_skip(self):
        self.commit({"case_test.go": SKIPPED_TEST})
        self.verify({"case_test.go": None, "test/case_test.go": SKIPPED_TEST})

    def test_relocation_with_new_or_edited_skip(self):
        for name, prior in (("added", SKIPPED_TEST.replace('t.Skip("fixture")', '')),
                            ("edited", SKIPPED_TEST.replace("fixture", "old"))):
            with self.subTest(name=name):
                src = name + "_test.go"
                self.commit({src: prior})
                self.verify({src: None, "test/" + src: SKIPPED_TEST}, "skip")

    def test_new_and_modified_test_skip(self):
        self.verify({"new_test.go": SKIPPED_TEST}, "skip")
        self.verify({"a_test.go": SKIPPED_TEST}, "skip")

    def test_ambiguous_move_keeps_skip_check(self):
        self.commit({"case_test.go": SKIPPED_TEST})
        self.verify({"case_test.go": None, "one_test.go": SKIPPED_TEST, "two_test.go": SKIPPED_TEST}, "skip")

    def test_nonstandard_go_suite_keeps_skip_check(self):
        self.commit({"case.test.go": SKIPPED_TEST})
        self.verify({"case.test.go": None, "test/case.test.go": SKIPPED_TEST}, "skip")

    def test_intact_move_keeps_destination_checks(self):
        text = 'package demo\nvar price float64\n'
        self.commit({"price_test.go": text})
        self.verify({"price_test.go": None, "cmd/gelt-btc-paper/price_test.go": text}, "btc-float64")

    def test_btc_precision(self):
        path = "cmd/gelt-btc-paper/price.go"
        self.verify({path: "package main\nvar price int64"})
        self.verify({path: "package main\nvar price float64"}, "btc-float64")

    def test_guard(self):
        self.verify({"note": "fixed", "new_test.go": "func TestOK(t *testing.T) {}",
                     "go.mod": MOD.replace("v1.0.0", "v1.1.0"),
                     "docs/lock.md": "Tier 3 (locked) " + LIVE,
                     "locked_test.go": "// Tier 3 (locked) " + LIVE,
                     "paper.go": "https://paper-api.alpaca.markets"})
        self.verify({"prod.go": "// Tier 3 (locked) " + LIVE.upper()}, "live")
        self.verify({"new_test.go": LIVE}, "live")
        self.verify({"a_test.go": None}, "delete")
        self.verify({"x_test.go": 't.Skip("later")'}, "skip")
        self.verify({"x_test.go": 'other.Skipf("later")'}, "skip")
        self.verify({"x_test.go": 'package demo\nimport "testing"\nfunc TestX(t *testing.T) { t.\nSkip("reason") }'}, "skip")
        self.verify({"x_test.go": 'package demo\nimport "testing"\nfunc TestX(t *testing.T) { t.\nLog("reason") }'})
        self.verify({"x_test.go": 'package demo\nimport "testing"\nfunc TestX(t *testing.T) { t.\nSkipNow() }'}, "skip")
        self.verify({"go.mod": MOD + "require (\n example.org/new v1.0.0 // indirect\n)\n"}, "require")

    def test_guide_references(self):
        self.verify({"AGENTS.md": "[guide](docs/g.md#intro) `python3 scripts/check.py`",
                     "docs/g.md": "# Intro", "scripts/check.py": "",
                     "pkg/AGENTS.md": "[root](../AGENTS.md) `docs/g.md`"})
        self.verify({"scripts/check.py": None}, "dead-path")
        self.verify({"scripts/check.py": "", "docs/g.md": None}, "dead-path")
        self.verify({"docs/g.md": "", "pkg/AGENTS.md": "`./missing.sh run`"}, "dead-path")
        self.verify({"pkg/AGENTS.md": "typo fixed", "AGENTS.md": "x\n" * 150})
        self.verify({"AGENTS.md": "x\n" * 151}, "guide-size")
        self.verify({"AGENTS.md": "é" * 4097}, "guide-size")

    def test_broker_freshness(self):
        path = "pkg/broker/AGENTS.md"
        today = datetime.now(timezone.utc).date()
        self.verify({path: f"last_verified: {today - timedelta(days=90)}"})
        self.commit({path: f"last_verified: {today - timedelta(days=91)}"})
        self.verify({"note": "unrelated edit"}, "freshness")
        self.verify({path: "last_verified: 2026-02-30"}, "freshness")
        self.verify({path: "missing date"}, "freshness")
        self.verify({path: None}, "freshness")

    def test_broker_body(self):
        path = "pkg/broker/client.go"
        branch = "func call() error {\nif resp.StatusCode < 200 || resp.StatusCode >= 300 {\n"
        end = "return statusError(resp.StatusCode)\n}\nreturn nil\n}"
        self.verify({path: branch + "capture(resp.Body)\n" + end})
        self.verify({path: branch + end}, "http-raw-error")
        self.verify({path: branch + end + "\n// unrelated change"})
        self.verify({path: branch + "return record(resp)\n}\nreturn nil\n}"})
        self.verify({path: branch + "io.Copy(io.Discard, resp.Body)\n" + end}, "http-raw-error")
        self.verify({path: "if resp.StatusCode == 200 { io.Copy(io.Discard, resp.Body) }"})
        self.verify({path: "if r.StatusCode != http.StatusOK { return err }"}, "http-raw-error")
        self.verify({path: "data, err := io.ReadAll(r.Body)\nif r.StatusCode != http.StatusOK { return save(data) }"})

    def test_paper_body(self):
        path = "cmd/gelt-btc-paper/new.go"
        branch = "if resp.StatusCode >= 300 { return err }"
        self.verify({path: branch}, "http-raw-error")
        self.verify({path: branch + "\n// unrelated change"})
        self.verify({path: "data, err := io.ReadAll(resp.Body)\n" + branch})

    def test_scoped_marker(self):
        path = "a_test.go"
        marker = json.dumps(["delete", path, self.git("rev-parse", "HEAD:"+path), "0"*40, ""])
        self.verify({".github/diff-approvals": marker, path: None}, "delete")
        self.commit({path: "package demo"})
        self.verify({path: None})
        self.commit({"other_test.go": "package demo"})
        self.verify({"other_test.go": None}, "delete")


if __name__ == "__main__":
    unittest.main()
