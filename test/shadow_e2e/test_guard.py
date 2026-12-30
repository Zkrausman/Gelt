"""Small committed Git graphs for the Linux import ratchet."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

GUARD = Path(__file__).resolve().parents[2] / "scripts/diff_guard.py"
CMDS = ("attended", "barbell-paper", "books-fixture", "btc-paper", "execsim", "lifecycle",
        "openai-costs", "qualify", "shadow-fleet")
DEBT = "testdata/wiring_debt.txt"
MAIN = "cmd/gelt-shadow-fleet/main.go"
EMPTY = "package main\nfunc main() {}\n"
ISLANDS = [f"gelt/pkg/p{i}" for i in range(4)]


class WiringGuard(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.git("init", "-q")
        self.write("go.mod", "module gelt\ngo 1.26.0\n")
        self.write("go.sum", "")
        for cmd in CMDS:
            self.write(f"cmd/gelt-{cmd}/main.go", EMPTY)
        self.write("internal/core/core.go", "package core\n")
        self.write(MAIN, 'package main\nimport _ "gelt/internal/core"\nfunc main() {}\n')
        for i in range(4):
            self.write(f"pkg/p{i}/p.go", f"package p{i}\n")

    def write(self, name, data):
        target = self.root / name
        target.parent.mkdir(exist_ok=True, parents=True)
        target.write_text(data)

    def git(self, *args):
        return subprocess.check_output(
            ["git", "-c", "user.name=Fixture", "-c", "user.email=test@example.org", *args],
            cwd=self.root, env=self.env, text=True).strip()

    def commit(self):
        self.git("add", "-A")
        self.git("commit", "-qm", "fixture")
        return self.git("rev-parse", "HEAD")

    def check(self, *errors, base="HEAD^", head="HEAD"):
        result = subprocess.run(["python3", GUARD, base, head], cwd=self.root,
                                env=self.env, text=True, capture_output=True)
        self.assertEqual(result.returncode, int(bool(errors)), result.stdout + result.stderr)
        for item in errors:
            self.assertIn(item, result.stdout)
        return result.stdout

    def test_inherited_visible_and_manifest_cap(self):
        base = self.commit()
        self.write(DEBT, "")
        self.commit()
        output = self.check()
        for name in ISLANDS:
            self.assertIn(f"wiring-base-island {base} {name}\n", output)
        self.write(DEBT, "\n".join(ISLANDS))
        self.commit()
        self.check("wiring-debt-cap", "wiring-debt-increase")

    def test_repeated_entries_count_toward_cap(self):
        self.commit()
        self.write(DEBT, "# Existing entries\n" + "\n".join(ISLANDS[:3]))
        self.commit()
        self.check()
        self.write(DEBT, "\n".join(ISLANDS[:3]) + "\n  gelt/pkg/p0 # repeated\n")
        self.commit()
        self.check("wiring-debt-cap", "wiring-debt-duplicate")

    def test_new_package_cannot_be_waived(self):
        self.commit()
        self.write("pkg/new/new.go", "package newpkg\n")
        self.write("cmd/unapproved/main.go",
                   'package main\nimport _ "gelt/pkg/new"\nfunc main() {}\n')
        self.write(DEBT, "gelt/pkg/new\n")
        self.commit()
        self.check('["wiring-unreachable", "gelt/pkg/new"]')

    def test_divergent_base_tip_cannot_hide_a_lost_import(self):
        self.write(DEBT, "")
        common = self.commit()
        self.write(MAIN, EMPTY)
        tip = self.commit()
        self.git("switch", "-qc", "candidate", common)
        self.write(MAIN, EMPTY)
        self.write("note", "distinct head")
        self.commit()
        output = self.check('["wiring-unreachable", "gelt/internal/core"]', base=tip)
        self.assertIn(f"wiring-base-island {common} {ISLANDS[0]}", output)

    def test_each_revision_resolves_its_own_dependency(self):
        self.write(DEBT, "")
        self.write(MAIN, 'package main\nimport _ "gelt/adapter"\nfunc main() {}\n')
        self.write("go.mod", "module gelt\ngo 1.26.0\nrequire gelt/adapter v0.0.0\n"
                   "replace gelt/adapter => ./adapter\n")
        self.write("adapter/go.mod", "module gelt/adapter\ngo 1.26.0\n")
        self.write("adapter/a.go", 'package adapter\nimport _ "gelt/internal/core"\n')
        base = self.commit()
        self.write("adapter/a.go", "package adapter\n")
        head = self.commit()
        # Neither graph may use the current checkout, even with dirty sources.
        self.git("switch", "-q", "--detach", base)
        self.write("adapter/a.go", "invalid source\n")
        self.check('["wiring-unreachable", "gelt/internal/core"]', base=base, head=head)

    def test_broken_base_is_not_an_empty_baseline(self):
        self.write(DEBT, "")
        self.write(MAIN, 'package main\nimport _ "gelt/missing"\nfunc main() {}\n')
        base = self.commit()
        self.write(MAIN, 'package main\nimport _ "gelt/internal/core"\nfunc main() {}\n')
        self.commit()
        self.check('["wiring-graph-error", "base"', base)


if __name__ == "__main__":
    unittest.main()
