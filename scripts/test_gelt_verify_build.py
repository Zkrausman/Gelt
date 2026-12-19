"""Exercise the verifier as a process against real, disposable Go binaries."""

import hashlib
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]
UNITS = ("gelt-crypto-shadow.service", "gelt-crypto-shadow.timer", "gelt-crypto-shadow-watch.service")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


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
        (src / "go.mod").write_text("module gelt/cmd/gelt-crypto-shadow\n\ngo 1.26.0\n")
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
        run("go", "build", "-p", "1", "-buildvcs=true", "-ldflags=-s -w -buildid=fixture", "-o", cls.clean, ".")
        run("go", "build", "-p", "1", "-buildvcs=false", "-o", cls.unstamped, ".")
        main.write_text(main.read_text() + "// changed\n")
        run("go", "build", "-p", "1", "-buildvcs=true", "-o", cls.dirty, ".")
        cls.clean.chmod(0o600)
        cls.tool = run("go", "env", "GOVERSION")
        cls.units = cls.root / "units"
        cls.units.mkdir()
        for name in UNITS:
            (cls.units / name).write_text(name)
        cls.hashes = [digest(cls.units / name) for name in UNITS]
        cls.reader = cls.root / "reader"
        # Build once, outside the measured inspection. No Go or Git on the inspection PATH.
        for key in ("GIT_DIR", "GIT_WORK_TREE"):
            del env[key]
        subprocess.run(["go", "build", "-buildvcs=false", "-o", cls.reader, "./cmd/gelt-verify-build"],
                       cwd=ROOT, env=env, check=True)

    def check_candidate(self, path, *, revision=None, tool=None, sha=None, hashes=None,
                        profile="crypto-shadow", success=False, units=None):
        with tempfile.TemporaryDirectory(dir=self.root) as directory:
            watched = Path(directory)
            env = {"PATH": "/absent"}
            for key in ("HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "GOCACHE", "TMPDIR", "GOPATH"):
                env[key] = str(watched / key)
                Path(env[key]).mkdir()
            (watched / "XDG_CONFIG_HOME/go/telemetry/local").mkdir(parents=True)
            before = sorted(watched.rglob("*"))
            trace = self.root / "trace"
            trace.write_bytes(b"")
            args = [revision or self.revision, tool or self.tool, profile, path, sha or digest(path),
                    units or self.units, *(self.hashes if hashes is None else hashes)]
            result = subprocess.run([
                "/usr/bin/bwrap", "--unshare-net", "--ro-bind", "/", "/", "--dev", "/dev",
                "--proc", "/proc", "--bind", trace, trace, "--", "/usr/bin/strace",
                "-f", "-qq", "-o", trace, "-e", "trace=%process,%network,%file,write,writev",
                self.reader, *args,
            ], env=env, capture_output=True, text=True)
            calls = trace.read_text()
            self.assertEqual(len(re.findall(r"\bexecve(?:at)?\(", calls)), 1, result.stderr)
            for line in calls.splitlines():
                if re.search(r"\bclone3?\(", line):
                    self.assertIn("CLONE_THREAD", line)
                self.assertNotRegex(line, r"\b(fork|vfork|socket|socketpair|connect|sendto|bind|"
                                          r"unlink\w*|rename\w*|chmod|mkdir\w*|truncate|creat)\("
                                          r"|O_(WRONLY|RDWR|CREAT|TRUNC)|writev?\((?![12],)")
            self.assertEqual(sorted(watched.rglob("*")), before)
            if success:
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stderr, "")
                self.assertEqual(result.stdout, f"vcs=git vcs.revision={self.revision} vcs.modified=false "
                                 f"toolchain={self.tool} profile=crypto-shadow sha256={digest(path)} "
                                 + " ".join(f"{n}={h}" for n, h in zip(UNITS, self.hashes)) + "\n")
            else:
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertEqual(result.stdout, "")
                self.assertEqual(result.stderr, "gelt-verify-build: verification failed\n")

    def test_source_and_destination(self):
        self.check_candidate(self.clean, success=True)
        dest = self.root / "installed"
        dest.mkdir()
        for name in UNITS:
            (dest / name).write_bytes((self.units / name).read_bytes())
        binary = dest / "copy"
        binary.write_bytes(self.clean.read_bytes())
        self.check_candidate(binary, units=dest, sha=digest(self.clean), success=True)
        for name in UNITS:
            (dest / name).write_bytes(b"changed")
            self.check_candidate(binary, units=dest)
            (dest / name).write_bytes((self.units / name).read_bytes())
        binary.write_bytes(binary.read_bytes() + b"changed")
        self.check_candidate(binary, sha=digest(self.clean))

    def test_pins(self):
        for options in (dict(revision="0"*40), dict(revision=self.revision[:12]),
                        dict(tool="go1.26.99"), dict(sha="0"*64), dict(hashes=[]),
                        dict(profile="attended"), dict(profile="unknown")):
            with self.subTest(options=options):
                self.check_candidate(self.clean, **options)
        for path in (self.unstamped, self.dirty, self.units / UNITS[0]):
            self.check_candidate(path)
        for path in (self.root, self.root / "absent"):
            self.check_candidate(path, sha=digest(self.clean))

    def test_matching_hash_bad_metadata(self):
        clean = self.clean.read_bytes()
        stamp = b"build\tvcs.revision=" + self.revision.encode()
        self.assertIn(stamp, clean)
        optional = re.search(rb"build\t-ldflags=[^\n]+", clean).group()
        duplicate = b"build\tvcs=git\n" + b"build\tx="
        # Go accepts a one-digit hour. Keep the record size by extending an optional key.
        short_hour = re.sub(rb"(build\tvcs.time=\d+-\d+-\d+T)\d\d:", rb"\g<1>1:", clean)
        short_hour = short_hour.replace(optional, optional.replace(b"-ldflags=", b"-ldflagsx="))
        self.assertEqual(len(short_hour), len(clean))
        bad = self.root / "bad"
        for name, data in (
            ("short-hour", short_hour),
            ("nested", clean.replace(stamp, b"build\tvcs.revision=" + b"1"*40)),
            ("wrong-key", clean.replace(stamp, stamp.replace(b"revision", b"revisioN"))),
            ("malformed", clean.replace(stamp, stamp.replace(b"=", b"!"))),
            ("duplicate", clean.replace(optional, duplicate.ljust(len(optional), b"x"))),
            ("ignored-line", clean.replace(optional, b"?" * len(optional))),
            ("truncated", clean[:64]), ("tail", clean[:-1]),
        ):
            with self.subTest(name=name):
                bad.write_bytes(data)
                self.check_candidate(bad)

    def test_no_reader_no_fallback(self):
        with self.assertRaises(FileNotFoundError):
            subprocess.run([self.root / "absent-reader", self.clean], check=True)


if __name__ == "__main__":
    unittest.main()
