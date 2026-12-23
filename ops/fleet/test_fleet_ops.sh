#!/usr/bin/env bash
set -euo pipefail
umask 077
work=$(mktemp -d /tmp/fleet-test.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
export HOME="$work" TMPDIR="$work"
tool=ops/fleet/backup_restore.sh
src=$work/source
archive=$work/snapshot
mkdir -p "$src"/{manifests,state}
echo '{"strategy_id":"test"}' > "$src/manifests/test.json"
echo '{"event":1}' > "$src/state/test.jsonl"
echo 1 > "$src/state/test.ledger"
echo '{}' > "$src/audit.jsonl"
python3 -IS - "$src/state/test.db" <<'PY'
import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.execute("CREATE TABLE events(id INTEGER)")
    db.execute("INSERT INTO events VALUES (1)")
PY

reject() {
    local rc=0
    "$@" || rc=$?
    [[ $rc == 1 ]] || { echo "expected rejection, got $rc" >&2; exit 1; }
}

cp -r "$src" "$work/original"
"$tool" --dry-run backup "$src" "$archive"
[[ ! -e $archive ]]
"$tool" backup "$src" "$archive"
reject "$tool" backup "$src" "$archive"
reject "$tool" backup "$src" "$src/nested"
"$tool" verify "$archive"
(cd "$archive/data" && sha256sum -c ../SHA256SUMS)
"$tool" drill "$archive"
diff -r "$src" "$archive/data"
diff -r "$src" "$work/original"
echo changed >> "$archive/data/audit.jsonl"
reject "$tool" verify "$archive"
reject "$tool" drill "$archive"
cp "$src/audit.jsonl" "$archive/data/"
ln -s "$work/original" "$archive/data/link"
reject "$tool" drill "$archive"
unlink "$archive/data/link"
echo extra >> "$archive/SHA256SUMS"
reject "$tool" verify "$archive"
touch "$src/state/test.db-wal"
reject "$tool" backup "$src" "$work/new"
unlink "$src/state/test.db-wal"
echo invalid > "$src/state/test.db"
reject "$tool" backup "$src" "$work/new"
[[ ! -e $work/new ]]

python3 -IS - "$work" <<'PY'
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import subprocess
import sys

root = Path(sys.argv[1])
export = root / "fleet.forward.json"
pid = root / "daemon.pid"
pid.write_text(str(os.getpid()))
bar = (datetime.now(timezone.utc).date() - timedelta(days=1)).isoformat() + "T00:00:00Z"
leg = dict(Initial="10", Cash="5", Qty="1/2", Basis="5", Mark="12", Realized="0", Unrealized="1")
book = dict(strategy_id="test", mode="live-forward", Freshness="current", Bars=1,
            bar_ts=bar, Initial="10", Peak="11", Equity="11", Legs=[leg])
data = dict(Schema="gelt.shadowfleet.forward.v1", mode="live-forward", expected_bar_ts=bar, Fleet=[book])


def check(*failed, minimum=0):
    export.write_text(json.dumps(data))
    before = [(p.read_bytes(), p.stat().st_mtime_ns) for p in (export, pid)]
    result = subprocess.run([sys.executable, "-IS", "ops/fleet/healthcheck.py", "--export", export,
                             "--pid-file", pid, "--min-free-bytes", str(minimum)], capture_output=True)
    assert result.returncode == int(bool(failed)), result
    report = json.loads(result.stdout)
    assert report["healthy"] == (not failed)
    assert {k for k, v in report["checks"].items() if not v} == set(failed), report
    assert before == [(p.read_bytes(), p.stat().st_mtime_ns) for p in (export, pid)]


check()
check("disk_ok", minimum=10**25)
book["bar_ts"] = "2000-01-01T00:00:00Z"
check("feed_fresh")
book["bar_ts"] = bar
leg["Basis"] = "4"
check("books_conserved")
leg["Basis"] = "5"
book["Equity"] = "12"
check("books_conserved")
book["Equity"] = "11"
pid.write_text("999999999")
check("pid_alive")
data["Fleet"] = []
check("feed_fresh", "books_conserved", "pid_alive")
PY

# Inspect disposable copies. Never execute a unit or a configured binary.
units="$work/units"
cp -R ops/fleet/systemd "$units"
python3 -IS ops/fleet/healthcheck.py --templates "$units"
reject python3 -IS ops/fleet/healthcheck.py --shadow-root "$work/absent"
python3 -IS - "$units" <<'PY'
from configparser import ConfigParser
from pathlib import Path
import shlex
import subprocess
import sys

root = Path(sys.argv[1])
for path in root.glob("*.service"):
    config = ConfigParser(interpolation=None, strict=True)
    config.read(path)
    service = config["Service"]
    for key in ("NoNewPrivileges", "PrivateTmp", "ProtectHome"):
        assert service[key] == "yes"
    assert service["ProtectSystem"] == "strict" and service["UMask"] == "0077"
    assert service["WorkingDirectory"] == "/var/local/gelt-shadow-%U"
    assert "EnvironmentFile" not in service and "Environment" not in service
    cmd = service["ExecStart"]
    assert "-paper" not in cmd and "-base-url" not in cmd
    args = shlex.split(cmd)
    if path.stem == "gelt-shadow-collect":
        assert config["Unit"]["OnSuccess"] == "gelt-shadow-forward.service"
        assert args[:4] == [":/usr/bin/env", "-i", "/bin/sh", "-ec"] and len(args) == 5
        script = args[4].replace("%%", "%")
        subprocess.run(["/bin/sh", "-n", "-c", script], check=True)
        assert shlex.split(script) == ["exec", "./gelt-shadow-fleet", "-op", "collect-bars",
            "-timeframe", "1d", "-from", "$(/usr/bin/cat start.utc)", "-to",
            "$(/usr/bin/date -u +%FT00:00:00Z)", "-out", "/var/local/gelt-shadow-%U/tape/bars.json"]
    else:
        assert args[:3] == ["/usr/bin/env", "-i", "./gelt-shadow-fleet"]
        if path.stem == "gelt-shadow-forward":
            assert service["Type"] == "oneshot" and service["PrivateNetwork"] == "yes"
            assert args[3:] == ["-mode", "live-forward", "-spine", "-manifests", "manifests",
                                "-state", "state", "-tape", "tape/bars.json"]
        else:
            assert "ReadWritePaths" not in service
            assert args[3:] == ["-op", "serve-cobalt", "-addr", "127.0.0.1:8090",
                                "-fleet", "state/forward/current/fleet.export.json",
                                "-lifecycle", "state/forward/current/snapshot.json"]
PY

# Isolated syntax check with a dummy executable and target dependencies.
if command -v systemd-analyze >/dev/null; then
    tree="$work/verify"
    mkdir -p "$tree"/{etc/systemd/system,usr/bin}
    cp "$units"/* "$tree/etc/systemd/system/"
    for target in sysinit basic shutdown timers; do
        printf '[Unit]\nDescription=Offline placeholder\n' > "$tree/etc/systemd/system/$target.target"
    done
    touch "$tree/usr/bin/env"
    chmod 755 "$tree/usr/bin/env"
    env -i PATH=/usr/bin:/bin HOME="$work" systemd-analyze --root="$tree" --man=no --generators=no verify \
        gelt-shadow-{collect.timer,collect.service,forward.service,cobalt.service}
fi
sed -i 's/127.0.0.1/0.0.0.0/' "$units/gelt-shadow-cobalt.service"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
echo 'fleet ops fixtures PASS'
