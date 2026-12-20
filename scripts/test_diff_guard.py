import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

GUARD = Path(__file__).with_name("diff_guard.py").resolve()
LIVE = "https://" + "api" + ".alpaca.markets"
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
