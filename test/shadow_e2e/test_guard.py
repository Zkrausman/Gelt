"""Small committed Git graphs for the Linux import ratchet."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

GUARD = Path(__file__).resolve().parents[2] / "scripts/diff_guard.py"
CMDS = ("attended", "books-fixture", "btc-paper", "execsim", "lifecycle",
        "openai-costs", "qualify", "shadow-fleet")


class WiringGuard(unittest.TestCase):
    def test_committed_imports_and_cap(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}

            def write(name, data):
                target = root / name
                target.parent.mkdir(exist_ok=True, parents=True)
                target.write_text(data)

            def git(*args):
                subprocess.check_call(["git", "-c", "user.name=Fixture", "-c",
                                       "user.email=test@example.org", *args],
                                      cwd=root, env=env)

            def commit():
                git("add", "-A")
                git("commit", "-qm", "fixture")

            def check(*expected):
                result = subprocess.run(["python3", GUARD, "HEAD^", "HEAD"],
                                        cwd=root, env=env, text=True,
                                        capture_output=True)
                self.assertEqual(result.returncode, int(bool(expected)), result.stderr)
                for item in expected:
                    self.assertIn(item, result.stdout)

            git("init", "-q")
            write("go.mod", "module gelt\ngo 1.26.0\n")
            write("go.sum", "")
            main = "package main\nfunc main() {}\n"
            for cmd in CMDS:
                write(f"cmd/gelt-{cmd}/main.go", main)
            write("internal/core/core.go", "package core\n")
            write("cmd/gelt-shadow-fleet/main.go",
                  'package main\nimport _ "gelt/internal/core"\nfunc main() {}\n')
            debt = "testdata/wiring_debt.txt"
            names = [f"gelt/pkg/p{i}" for i in range(4)]
            for i in range(3):
                write(f"pkg/p{i}/p.go", f"package p{i}\n")
            commit()
            write(debt, "\n".join(names[:3]))
            commit()
            check()
            write("pkg/p3/p.go", "package p3\n")
            write("cmd/unapproved/main.go",
                  'package main\nimport _ "gelt/pkg/p3"\nfunc main() {}\n')
            commit()
            write(debt, "\n".join(names))
            check("wiring-unreachable", names[3])
            commit()
            check("wiring-debt-cap", "wiring-debt-increase")
            write(debt, "\n".join(names[:3]))
            write("cmd/gelt-attended/main.go",
                  'package main\nimport _ "gelt/pkg/p3"\nfunc main() {}\n')
            commit()
            check()


if __name__ == "__main__":
    unittest.main()
