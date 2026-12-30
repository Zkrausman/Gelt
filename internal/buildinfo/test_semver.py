"""Run with python3 -B internal/buildinfo/test_semver.py (requires PyYAML)."""
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import yaml


class TagWorkflow(unittest.TestCase):
    def setUp(self):
        path = Path(__file__).resolve().parents[2] / ".github/workflows/semver-tag.yml"
        workflow = yaml.load(path.read_text(), Loader=yaml.BaseLoader)
        self.assertEqual(workflow["on"], {"push": {"branches": ["master"]}})
        self.assertEqual(workflow["permissions"], {"contents": "write"})
        self.assertEqual(workflow["concurrency"], {
            "group": "semver-tag-master", "cancel-in-progress": "false"})
        checkout, step = workflow["jobs"]["tag"]["steps"]
        self.assertEqual(checkout, {"uses": "actions/checkout@v4", "with": {"fetch-depth": "0"}})
        self.assertEqual(step["shell"], "python3 {0}")
        self.script = compile(step["run"], str(path), "exec")
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.env = {
            "HOME": temp.name, "PATH": "/usr/bin:/bin", "GIT_ALLOW_PROTOCOL": "",
            "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.invalid",
            **step["env"],
        }
        self.pushes = []
        self.git("init", "-q", "--template=")
        self.commit("initial")

    def git(self, *args):
        return subprocess.run(["git", *args], check=True, text=True, stdout=subprocess.PIPE,
                              cwd=self.root, env=self.env).stdout.rstrip("\n")

    def commit(self, message):
        self.git("commit", "--allow-empty", "-qm", message)
        return self.git("rev-parse", "HEAD")

    def invoke(self):
        # Use real local history and annotation, but never execute a push.
        def local(argv, **kwargs):
            self.assertEqual(argv[0], "git")
            if argv[1] == "push":
                self.pushes.append(argv[2:])
                return ""
            self.assertIn(argv[1], ("tag", "log"))
            return self.git(*argv[1:])

        with patch.object(subprocess, "check_output", local):
            try:
                exec(self.script, {})
            except SystemExit as exc:
                self.assertEqual(exc.code, 0)

    def test_release_sequence(self):
        # With no reachable tag, start at 0.1.0. An orphan never selects the base.
        orphan = self.git("commit-tree", "HEAD^{tree}", "-m", "detached")
        self.git("tag", "v0.99.0", orphan)
        for message, expected in [
            ("fix: first", "v0.1.1"),
            ("feat(cli): version", "v0.2.0"),
            ("FLEET-42 perf(io): speed (#1)", "v0.2.1"),
            ("FLEET-42: feat!: new API", "v0.3.0"),
            ("docs: text\n\nBREAKING CHANGE: format", "v0.4.0"),
            ("routine $(touch BAD)", "v0.4.1"),
        ]:
            with self.subTest(message=message):
                commit = self.commit(message)
                self.invoke()
                self.assertEqual(self.pushes[-1], ["origin", "refs/tags/" + expected])
                self.assertEqual(self.git("rev-parse", expected + "^{}"), commit)
        self.assertFalse((self.root / "BAD").exists())

    def test_breaking_change_mention_is_routine(self):
        self.git("tag", "v0.1.0")
        self.commit("docs: explain the BREAKING CHANGE footer")
        self.invoke()
        self.assertEqual(self.pushes, [["origin", "refs/tags/v0.1.1"]])

    def test_newer_push_runs_first(self):
        self.git("tag", "-a", "v0.1.0", "-m", "baseline")
        older = self.commit("FLEET-857: feat(cli): display provenance (#725)")
        newer = self.commit("fix: follow-up (#726)")
        self.invoke()
        self.assertEqual(self.git("cat-file", "-t", "v0.2.0"), "tag")
        self.assertEqual(self.git("rev-parse", "v0.2.0^{}"), newer)
        self.assertIn("#726", self.git("tag", "-l", "v0.2.0", "--format=%(contents)"))
        self.invoke()
        self.git("checkout", "-q", "--detach", older)
        self.invoke()
        self.assertEqual(self.pushes, [["origin", "refs/tags/v0.2.0"]])
        self.assertEqual(self.git("tag", "--points-at", "HEAD"), "")

    def test_delayed_patch_cannot_backfill_an_older_release(self):
        self.git("tag", "v0.1.0")
        older = self.commit("fix: routine")
        self.commit("feat!: breaking")
        self.invoke()
        self.git("checkout", "-q", "--detach", older)
        self.invoke()
        self.assertEqual(self.pushes, [["origin", "refs/tags/v0.2.0"]])
        self.assertEqual(self.git("tag", "--list"), "v0.1.0\nv0.2.0")


if __name__ == "__main__":
    unittest.main()
