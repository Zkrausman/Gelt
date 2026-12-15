"""Exercise the verifier as a process against real, disposable Go binaries."""

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


VERIFY = Path(__file__).resolve().with_name("gelt-verify-build")


class VerifyBuild(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        scratch = tempfile.TemporaryDirectory()
        cls.addClassCleanup(scratch.cleanup)
        cls.root = Path(scratch.name)
        src = cls.root / "src"
        src.mkdir()
        # Never inherit the caller's Git checkout, index, config or build flags.
        env = {k: os.environ[k] for k in ("PATH", "GOCACHE", "TMPDIR") if k in os.environ}
        env.update(
            HOME=str(cls.root), GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,
            GOTOOLCHAIN="local", GOENV="off", GOPROXY="off", GOWORK="off",
        )

        def run(*args):
            return subprocess.check_output(args, cwd=src, env=env, text=True).strip()

        run("git", "init", "-q", "--object-format=sha1")
        env.update(GIT_DIR=str(src / ".git"), GIT_WORK_TREE=str(src))
        (src / "go.mod").write_text("module example.org/fixture\n\ngo 1.26.0\n")
        main = src / "main.go"
        main.write_text("package main\nfunc main() { panic(\"never execute\") }\n")
        run("git", "add", "go.mod", "main.go")
        run(
            "git", "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid",
            "commit", "-qm", "fixture",
        )
        cls.revision = run("git", "rev-parse", "HEAD")
        cls.clean = cls.root / "clean binary"
        cls.dirty = cls.root / "dirty"
        cls.unstamped = cls.root / "unstamped"
        run("go", "build", "-p", "1", "-buildvcs=true", "-o", cls.clean, ".")
        run("go", "build", "-p", "1", "-buildvcs=false", "-o", cls.unstamped, ".")
        main.write_text(main.read_text() + "// changed\n")
        run("go", "build", "-p", "1", "-buildvcs=true", "-o", cls.dirty, ".")
        cls.clean.chmod(0o600)

    def test_exact_clean_receipt(self):
        result = subprocess.run(
            [VERIFY, self.revision, self.clean], capture_output=True, text=True, check=True,
        )
        digest = hashlib.sha256(self.clean.read_bytes()).hexdigest()
        self.assertEqual(
            result.stdout, f"vcs=git vcs.revision={self.revision} vcs.modified=false sha256={digest}\n",
        )
        self.assertEqual(result.stderr, "")

    def test_replacement_during_inspection(self):
        # Switch the name after the real Go tool reads it, before it returns to the verifier.
        target = self.root / "candidate"
        shutil.copyfile(self.clean, target)
        shim = self.root / "bin" / "go"
        shim.parent.mkdir()
        shim.write_text('#!/bin/sh\nset -eu\nPATH=${PATH#*:}\ngo "$@"\nmv replacement candidate\n')
        shim.chmod(0o700)
        (self.root / "replacement").write_bytes(b"substituted")
        result = subprocess.run(
            [VERIFY, self.revision, target], cwd=self.root, capture_output=True, text=True,
            env={"PATH": f"{shim.parent}:{os.environ['PATH']}"},
        )
        self.assertEqual(target.read_bytes(), b"substituted")
        self.assertEqual(result.returncode, 1)
        self.assertIn("binary changed", result.stderr)
        self.assertEqual(result.stdout, "")

    def test_rejection_never_issues_receipt(self):
        wrong = "0" * 40 if self.revision != "0" * 40 else "1" * 40
        for revision, path, status, diagnostic in (
            (wrong, self.clean, 1, "vcs.revision"),
            (self.revision[:12], self.clean, 2, "usage"),
            (self.revision, self.dirty, 1, "vcs.modified"),
            (self.revision, self.unstamped, 1, "vcs"),
            (self.revision, self.root / "absent", 1, "gelt-verify-build"),
            (self.revision, self.root, 1, "gelt-verify-build"),
            (self.revision, VERIFY, 1, "gelt-verify-build"),
        ):
            with self.subTest(path=path.name, revision=revision):
                result = subprocess.run([VERIFY, revision, path], capture_output=True, text=True)
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(result.stdout, "")
                self.assertIn(diagnostic, result.stderr)


if __name__ == "__main__":
    unittest.main()
