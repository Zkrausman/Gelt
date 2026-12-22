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
echo 'fleet ops fixtures PASS'
