#!/usr/bin/env bash
set -euo pipefail
umask 077
work=$(mktemp -d /tmp/fleet-test.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
# Build before switching HOME to retain the caller's offline compiler cache.
# The parent verification runner owns the heavy-test lock.
GOPROXY=off go build -buildvcs=false -p 2 -o "$work/gelt-shadow-fleet" ./cmd/gelt-shadow-fleet
# Only the disposable lifecycle drill needs a historical clock. Inject the
# fixture timestamp at the existing CLI time argument, never in the evaluator.
python3 -IS - "$work" <<'PYTHON'
import json
from pathlib import Path
import sys

work = Path(sys.argv[1])
main = Path("cmd/gelt-shadow-fleet/main.go").resolve()
source = main.read_text()
call = "err = evalBarbellLifecycle(os.Args[1:], os.Stdout, time.Now().UTC())"
assert source.count(call) == 1
fixture = work / "fixture.go"
fixture.write_text(source.replace(call, """
    raw, readErr := os.ReadFile("clock")
    if readErr != nil { panic(readErr) }
    at, parseErr := time.Parse(time.RFC3339, string(raw))
    if parseErr != nil { panic(parseErr) }
    err = evalBarbellLifecycle(os.Args[1:], os.Stdout, at)
"""))
(work / "fixture.json").write_text(json.dumps({"Replace": {str(main): str(fixture)}}))
PYTHON
GOPROXY=off go build -buildvcs=false -p 2 -overlay "$work/fixture.json" -o "$work/clocked" ./cmd/gelt-shadow-fleet
export HOME="$work" TMPDIR="$work"
python3 -BS -m unittest ops.fleet.test_quarantine_options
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
# A schedule or persistence change still requires a full-byte pin update.
for name in gelt-shadow-barbell gelt-options-audit gelt-barbell-lifecycle gelt-shadow-etf gelt-options-snapshot; do
    timer="$units/$name.timer"
    if [[ $name == gelt-options-snapshot ]]; then
        sed -i 's/^Persistent=false$/Persistent=true/' "$timer"
    else
        sed -i 's/^Persistent=true$/Persistent=false/' "$timer"
    fi
    reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
    cp "ops/fleet/systemd/$name.timer" "$timer"
done
touch "$units/unexpected.timer"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
unlink "$units/unexpected.timer"
python3 -IS ops/fleet/healthcheck.py --templates "$units"
reject python3 -IS ops/fleet/healthcheck.py --shadow-root "$work/absent"
echo '{"schema":"gelt.etf.forward.v1","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","books":[{"equity":"15000000/68701","spy_equity":"201825/824"}]}' > "$work/etf.forward.json"
python3 -IS ops/fleet/healthcheck.py --etf-forward "$work/etf.forward.json"
sed -i 's|201825/824|201825/0|' "$work/etf.forward.json"
reject python3 -IS ops/fleet/healthcheck.py --etf-forward "$work/etf.forward.json"
python3 -IS - "$units" <<'PY'
from configparser import ConfigParser
from pathlib import Path
import shlex
import subprocess
import sys

root = Path(sys.argv[1])
assert len(list(root.iterdir())) == 14
daily = {
    "gelt-shadow-barbell": "*-*-* 00:15:00 UTC",
    "gelt-barbell-lifecycle": "*-*-* 00:25:00 UTC",
    "gelt-options-audit": "Mon..Fri *-*-* 21:15:00 UTC",
    "gelt-shadow-etf": "Mon..Fri *-*-* 22:05:00 UTC",
}
for name, schedule in daily.items():
    unit = ConfigParser(interpolation=None, strict=True)
    unit.read(root / (name + ".timer"))
    assert dict(unit["Timer"]) == {"oncalendar": schedule, "persistent": "true",
                                   "unit": name + ".service"}
    assert dict(unit["Install"]) == {"wantedby": "timers.target"}
timer = (root / "gelt-options-snapshot.timer").read_text().splitlines()
assert timer[2:] == ["", "[Timer]", "OnCalendar=Mon..Fri *-*-* 15:00:00 UTC",
                    "OnCalendar=Mon..Fri *-*-* 19:45:00 UTC", "Persistent=false",
                    "Unit=gelt-options-snapshot.service", "", "[Install]", "WantedBy=timers.target"]
assert timer[0] == "[Unit]" and timer[1].startswith("Description=")
for path in root.glob("*.service"):
    config = ConfigParser(interpolation=None, strict=True)
    config.read(path)
    service = config["Service"]
    for key in ("NoNewPrivileges", "PrivateTmp"):
        assert service[key] == "yes"
    assert service["ProtectSystem"] == "strict" and service["UMask"] == "0077"
    assert service["WorkingDirectory"] == "%h/.local/state/gelt-shadow"
    for key in ("ProtectHome", "PrivateDevices", "ReadWritePaths", "CapabilityBoundingSet"):
        assert key not in service
    if path.stem in ("gelt-shadow-barbell", "gelt-options-audit", "gelt-barbell-lifecycle"):
        # Separate synthetic drills exercise these offline commands.
        continue
    if path.stem == "gelt-shadow-etf":
        assert service["Type"] == "oneshot" and service["StateDirectoryMode"] == "0700"
        assert service["StateDirectory"] == "gelt-shadow/etf-snapshots gelt-shadow/etf-forward"
        assert "EnvironmentFile" not in service and "Environment" not in service
        args = shlex.split(service["ExecStart"])
        assert args[:5] == [":/usr/bin/env", "-i", "/usr/bin/python3", "-IS", "-c"]
        home = root.parent / "ETF home $test"
        stage = home / ".local/state/gelt-shadow"
        stage.mkdir(parents=True)
        stub = stage / "gelt-shadow-fleet"
        stub.write_text("""#!/usr/bin/python3 -IS
from pathlib import Path
import sys
with open("calls", "a") as stream:
    print(repr(sys.argv[1:]), file=stream)
if sys.argv[2] == "collect-etf-bars":
    print("private-canary", file=sys.stderr)
    sys.stdout.buffer.write(Path("receipt").read_bytes())
    sys.exit(int(Path("status").read_text()))
sys.exit(7 if Path("fail-replay").exists() else 0)
""")
        stub.chmod(0o700)
        digest = "ab" * 32
        valid = '{"sha256":"' + digest + '","sessions":126}' + chr(10)
        calls = stage / "calls"
        snapshots, forward = stage / "etf-snapshots", stage / "etf-forward"
        collect = ["-op", "collect-etf-bars", "-out", str(snapshots), "-env-file",
                   str(home / ".config/gelt-shadow/marketdata.env")]
        replay = ["-op", "simulate-etf-shadow", "-lowvol", "-tape", str(snapshots / (digest + ".json")),
                  "-out", str(forward)]
        for receipt, status, rc in [(valid, 0, 0), (valid, 1, 1), ("private-canary", 0, 1),
                                    (valid * 2, 0, 1), (valid.replace(digest, "../bad"), 0, 1),
                                    (valid.replace("126", "119"), 0, 1), (valid, 0, 7)]:
            calls.write_text("")
            (stage / "receipt").write_text(receipt)
            (stage / "status").write_text(str(status))
            if rc == 7:
                (stage / "fail-replay").touch()
            result = subprocess.run(["/usr/bin/env", *[a.replace("%h", str(home)) for a in args[1:]]],
                                    cwd=stage, capture_output=True)
            assert result.returncode == rc and not result.stdout and not result.stderr
            expected = [collect] if rc == 1 else [collect, replay]
            assert calls.read_text().splitlines() == list(map(repr, expected))
        continue
    if path.stem == "gelt-options-snapshot":
        assert set(config) == {"DEFAULT", "Unit", "Service"} and set(config["Unit"]) == {"description"}
        assert set(service) == {"type", "statedirectory", "statedirectorymode", "workingdirectory",
                                "execstart", "timeoutstartsec", "nonewprivileges", "protectsystem",
                                "privatetmp", "umask"}
        assert service["Type"] == "oneshot" and service["TimeoutStartSec"] == "4min"
        assert service["StateDirectory"] == "gelt-shadow/options-snapshots gelt-shadow/options-audit"
        assert service["StateDirectoryMode"] == "0700"
        assert service["ExecStart"] == (
            ':/usr/bin/env -i ./gelt-shadow-fleet -op collect-options '
            '-out "%h/.local/state/gelt-shadow/options-snapshots" '
            '-observed-at-file "%h/.local/state/gelt-shadow/options-audit/observed-at.txt" '
            '-env-file "%h/.config/gelt-shadow/marketdata.env"')
        # Substitute only the disposable home, preserving each argv boundary.
        home = root.parent / "options home"
        args = [arg.replace("%h", str(home)) for arg in shlex.split(service["ExecStart"])]
        assert args[-5] == str(home / ".local/state/gelt-shadow/options-snapshots")
        assert args[-3] == str(home / ".local/state/gelt-shadow/options-audit/observed-at.txt")
        fixture = home / ".config/gelt-shadow/marketdata.env"
        assert args[-1] == str(fixture)
        fixture.parent.mkdir(mode=0o700, parents=True)
        fixture.touch(mode=0o600)
        assert fixture.parent.stat().st_mode & 0o777 == 0o700
        assert fixture.stat().st_mode & 0o777 == 0o600
        continue
    if path.stem != "gelt-shadow-cobalt":
        leaf = "tape" if path.stem == "gelt-shadow-collect" else "state"
        assert service["StateDirectory"] == "gelt-shadow/" + leaf
        assert service["StateDirectoryMode"] == "0700"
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
            "$(/usr/bin/date -u +%FT00:00:00Z)", "-out", "$PWD/tape/bars.json"]
        # Run only a local argument recorder. No collector binary is present here.
        fake = root.parent / "private home"
        fake.mkdir()
        (fake / "start.utc").write_text("2025-01-01T00:00:00Z\n")
        stub = fake / "gelt-shadow-fleet"
        stub.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\n')
        stub.chmod(0o700)
        recorded = subprocess.check_output(["/usr/bin/env", "-i", "/bin/sh", "-ec", script],
                                           cwd=fake, text=True).splitlines()
        assert recorded[-2:] == ["-out", str(fake / "tape/bars.json")]
        assert recorded[4:6] == ["-from", "2025-01-01T00:00:00Z"]
    else:
        if path.stem == "gelt-shadow-forward":
            assert args[:3] == ["/usr/bin/env", "-i", "./gelt-shadow-fleet"]
            assert service["RestrictAddressFamilies"] == "AF_UNIX"
            assert service["Type"] == "oneshot" and service["PrivateNetwork"] == "yes"
            assert args[3:] == ["-mode", "live-forward", "-spine", "-manifests", "manifests",
                                "-state", "state", "-tape", "tape/bars.json"]
        else:
            assert service["RestrictAddressFamilies"] == "AF_INET AF_UNIX"
            assert "StateDirectory" not in service
            assert path.stem == "gelt-shadow-cobalt" and service["Type"] == "exec"
            assert service["Restart"] == "on-failure" and service["RestartSec"] == "30s"
            assert args[:11] == ["/usr/bin/env", "-i",
                                "GELT_COBALT_ETF_FORWARD=%h/.local/state/gelt-shadow/etf-forward/etf.forward.json",
                                "GELT_COBALT_OPTIONS_DIR=%h/.local/state/gelt-shadow/options-snapshots",
                                "GELT_COBALT_ETF_LOWVOL=%h/.local/state/gelt-shadow/etf-forward/etf.lowvol.forward.json",
                                "GELT_COBALT_BENCH_SUMMARY=%h/.local/state/gelt-shadow/bench/cobalt.bench.json",
                                "GELT_COBALT_BARBELL_FORWARD=%h/.local/state/gelt-shadow/barbell-forward/barbell.forward.json",
                                "GELT_COBALT_BARBELL_INVVOL=%h/.local/state/gelt-shadow/barbell-forward/barbell.invvol.forward.json",
                                "GELT_COBALT_LEADERBOARD=%h/.local/state/gelt-shadow/bench/barbell500-unified-trainval-leaderboard.json",
                                "GELT_COBALT_OPTIONS_AUDIT=%h/.local/state/gelt-shadow/options-audit/options.audit.json",
                                "./gelt-shadow-fleet"]
            # Exercise the cleared environment with an inert substitute, never the listener.
            home = root.parent / "Cobalt home"
            stage = home / ".local/state/gelt-shadow"
            prefix = [a.replace("%h", str(home)) for a in args[:10]]
            observed = subprocess.check_output([*prefix, "/usr/bin/env", "-0"],
                                               env={"UNRELATED": "synthetic",
                                                    "GELT_COBALT_BENCH_SUMMARY": "/wrong",
                                                    "GELT_COBALT_LEADERBOARD": "/wrong",
                                                    "GELT_COBALT_OPTIONS_AUDIT": "/wrong",
                                                    "GELT_COBALT_ETF_LOWVOL": "/wrong"})
            assert sorted(observed.rstrip(b"\0").decode().split("\0")) == [
                f"GELT_COBALT_BARBELL_FORWARD={stage}/barbell-forward/barbell.forward.json",
                f"GELT_COBALT_BARBELL_INVVOL={stage}/barbell-forward/barbell.invvol.forward.json",
                f"GELT_COBALT_BENCH_SUMMARY={stage}/bench/cobalt.bench.json",
                f"GELT_COBALT_ETF_FORWARD={stage}/etf-forward/etf.forward.json",
                f"GELT_COBALT_ETF_LOWVOL={stage}/etf-forward/etf.lowvol.forward.json",
                f"GELT_COBALT_LEADERBOARD={stage}/bench/barbell500-unified-trainval-leaderboard.json",
                f"GELT_COBALT_OPTIONS_AUDIT={stage}/options-audit/options.audit.json",
                f"GELT_COBALT_OPTIONS_DIR={stage}/options-snapshots"]
            assert args[11:] == ["-op", "serve-cobalt", "-addr", "127.0.0.1:8090",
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
        gelt-shadow-{collect.timer,collect.service,forward.service,cobalt.service,etf.service,etf.timer,barbell.service,barbell.timer} gelt-options-{snapshot,audit}.{service,timer} \
        gelt-barbell-lifecycle.{service,timer}
fi
python3 -BS -m ops.fleet.test_barbell_healthcheck "$work/gelt-shadow-fleet" "$work/clocked"
python3 -BS -m ops.fleet.test_options_audit_healthcheck "$work/gelt-shadow-fleet"
cobalt="$units/gelt-shadow-cobalt.service"
sed -i 's|GELT_COBALT_ETF_FORWARD=%h/|GELT_COBALT_ETF_FORWARD=|' "$cobalt"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
cp ops/fleet/systemd/gelt-shadow-cobalt.service "$cobalt"
sed -i 's|GELT_COBALT_OPTIONS_DIR=%h/|GELT_COBALT_OPTIONS_DIR=|' "$cobalt"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
cp ops/fleet/systemd/gelt-shadow-cobalt.service "$cobalt"
for key in GELT_COBALT_ETF_LOWVOL GELT_COBALT_BENCH_SUMMARY GELT_COBALT_LEADERBOARD GELT_COBALT_OPTIONS_AUDIT; do
    sed -i "s|$key=%h/|$key=|" "$cobalt"
    reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
    cp ops/fleet/systemd/gelt-shadow-cobalt.service "$cobalt"
done

# A real export of invented numbers, under a disposable service home.
# Never invoke serve-cobalt, install a unit or inspect a running process.
summary="$HOME/.local/state/gelt-shadow/bench/cobalt.bench.json"
mkdir -p "${summary%/*}"
template_check() {
    python3 -IS ops/fleet/healthcheck.py --templates "$units"
}
template_check
test ! -e "$summary"
/usr/bin/env -i "$work/gelt-shadow-fleet" -op export-cobalt-bench -evidence synthetic \
    -lead-net -100 -lead-dd 100 -batch17-net 0.000000000000000001 -batch17-dd 0 \
    -batch18-net 9007199254740993.25 -batch18-dd 12.345 \
    -batch20-net -1.2 -batch20-dd 99.999999999999999999 \
    -out "$summary" > "$work/summary-receipt"
test "$(stat -c %a "$summary")" = 600
cp "$summary" "$work/valid-summary"
template_check
cmp "$summary" "$work/valid-summary"
chmod 640 "$summary"
reject template_check
chmod 600 "$summary"
chmod 750 "${summary%/*}"
reject template_check
chmod 700 "${summary%/*}"
sed -i 's/NOT_QUALIFIED/QUALIFIED/' "$summary"
reject template_check
printf '{' > "$summary"
reject template_check
ln -sf "$work/valid-summary" "$summary"
reject template_check
unlink "$summary"
template_check
test ! -e "$summary"
inventory="$HOME/.local/state/gelt-shadow/options-snapshots"
mkdir -p "$inventory"
python3 -IS ops/fleet/healthcheck.py --templates "$units"
chmod 750 "$inventory"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
chmod 700 "$inventory"
mv "$inventory" "$work/private-captures"
ln -s "$work/private-captures" "$inventory"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
unlink "$inventory"
mv "$work/private-captures" "$inventory"
report="$HOME/.local/state/gelt-shadow/etf-forward/etf.forward.json"
mkdir -p "${report%/*}"
ln -s "$work/etf.forward.json" "$report"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
unlink "$report"
python3 -IS ops/fleet/healthcheck.py --templates "$units"
sed -i 's/127.0.0.1/0.0.0.0/' "$units/gelt-shadow-cobalt.service"
reject python3 -IS ops/fleet/healthcheck.py --templates "$units"
# Exercise the runbook against an isolated, invented entry and flat price tapes.
# No service, network collector, broker, credential file or listener is involved.
private="$work/offline inputs"
mkdir -p "$private"/{series,output}
python3 -IS - "$private" <<'PY'
from datetime import date, timedelta
import hashlib
import json
from pathlib import Path
import sys

root = Path(sys.argv[1])
stamp = "2025-02-06T19:44:00Z"
quotes = [dict(symbol="SPY250221C00100000", bid="3", ask="3.474", timestamp=stamp),
          dict(symbol="SPY250221C00105000", bid="1", ask="1.1", timestamp=stamp)]
record = dict(utc_date="2025-02-06", feed="indicative", quotes=quotes)
raw = json.dumps(record, separators=(",", ":")).encode()
name = hashlib.sha256(raw).hexdigest() + ".json"
(root / "series" / name).write_bytes(raw)
(root / "observed.txt").write_text(name + "=2025-02-06T19:45:00Z\n")

def tape(name, start, symbols, weekdays):
    sessions = []
    while start <= date(2025, 9, 10):
        if not weekdays or start.weekday() < 5:
            sessions.append((start - date(1970, 1, 1)).days * 86400)
        start += timedelta(days=1)
    bars = {symbol: [["100", "100"]] * len(sessions) for symbol in symbols}
    data = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY", source="synthetic",
                sessions=sessions, bars=bars)
    (root / name).write_text(json.dumps(data))

tape("etf.json", date(2021, 1, 4), ["GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"], True)
tape("crypto.json", date(2023, 3, 5), ["BTC/USD", "ETH/USD"], False)
PY

bin="$work/gelt-shadow-fleet"
/usr/bin/env -i "$bin" -op sync-options-watch \
    -dir "$private/series" -observed-at-file "$private/observed.txt" \
    -watch-out "$private/output/watch.txt" -root SPY -spot 101 -cash 250 -fee 0.65 -close-dte 2 \
    > "$work/watch-receipt"
/usr/bin/env -i "$bin" -op replay-barbell500-bench \
    -etf-tape "$private/etf.json" -crypto-tape "$private/crypto.json" \
    -out "$private/output/bench.json" -enforce-breaker > "$work/bench-receipt"

python3 -IS - "$work" "$private/output" <<'PY'
import hashlib
import json
from pathlib import Path
import stat
import sys

work, out = map(Path, sys.argv[1:])
watch, bench = out / "watch.txt", out / "bench.json"
for path in (watch, bench):
    assert path.lstat().st_mode == stat.S_IFREG | 0o600
assert watch.read_bytes() == b"SPY250221C00100000\nSPY250221C00105000\n"
receipt = json.loads((work / "watch-receipt").read_bytes())
assert receipt["feed"] == "indicative" and receipt["active_watch_count"] == 2
assert receipt["options_live_unlock_usd"] == "2500.00"
raw = bench.read_bytes()
assert json.loads((work / "bench-receipt").read_bytes()) == {"sha256": hashlib.sha256(raw).hexdigest()}
report = json.loads(raw)
assert report["candidate"] == "barbell500-volcap-lowvol" and report["enforce_breaker"] is True
assert [(r["stress"], r["final_equity"], r["dust"]) for r in report["runs"]] == [
    (1, 500, 0), (2, 500, 0), (3, 500, 0)]
for data in (report, receipt):
    assert data["tier3_locked"] is True and data["route"] == "ROUTE_SHADOW_ONLY"
    assert data["status"] == "NOT_QUALIFIED"
PY

# Pair the real offline publisher with the standalone healthcheck. An
# unchanged primary remains readable even if its optional sibling is invalid.
mkdir "$private/etf-forward"
python3 -IS - "$private/daily.json" <<'PY'
from datetime import date, timedelta
import json
from pathlib import Path
import sys

dates = []
day = date(2025, 1, 1)
while day <= date(2025, 7, 8):
    if day.weekday() < 5 and (day.month, day.day) not in {
            (1, 1), (1, 9), (1, 20), (2, 17), (4, 18), (5, 26), (6, 19), (7, 4)}:
        dates.append(str(day) + ("T05:00:00Z" if day < date(2025, 3, 9) else "T04:00:00Z"))
    day += timedelta(days=1)
assert len(dates) == 127
bars = {s: [dict(t=t, o=103, c=100) for t in dates] for s in ("GLD", "QQQ", "SMH", "SPY", "TLT", "XLE")}
bars["GLD"][120]["c"] = 110
bars["QQQ"][119]["c"] = 80
bars["QQQ"][120]["c"] = 120
bars["GLD"][125]["c"] = 112
tape = dict(as_of="2025-07-08T20:00:00Z", calendar="NYSE-2025-2027-v1", tier3_locked=True,
            route="ROUTE_SHADOW_ONLY", bars=bars)
Path(sys.argv[1]).write_text(json.dumps(tape))
PY
primary="$private/etf-forward/etf.forward.json"
secondary="$private/etf-forward/etf.lowvol.forward.json"
/usr/bin/env -i "$bin" -op simulate-etf-shadow -lowvol -tape "$private/daily.json" \
    -out "$private/etf-forward" > "$work/etf-receipt"
test -s "$secondary"
python3 -IS ops/fleet/healthcheck.py --etf-forward "$primary"
sed -i 's/"tape_sha256":"[0-9a-f]*"/"tape_sha256":"split"/' "$secondary"
reject python3 -IS ops/fleet/healthcheck.py --etf-forward "$primary"
mv "$secondary" "$work/split-generation"
python3 -IS ops/fleet/healthcheck.py --etf-forward "$primary"

# Exercise only the finite, offline spine. Never run the collector or listener.
stage="$HOME/.local/state/gelt-shadow"
mkdir -p "$stage"/{manifests,state,tape}
mv "$work/gelt-shadow-fleet" "$stage/"
cp cmd/gelt-shadow-fleet/manifests/daily/{btc,eth}-daily.json "$stage/manifests/"
python3 -IS - "$stage" <<'PY'
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path
import sys

today = datetime.now(timezone.utc).date()
frames = []
for n in range(6, 0, -1):
    opened = today - timedelta(days=n)
    bars = [dict(Symbol=coin + "/USD", T=str(opened) + "T00:00:00Z", Closed=True,
                 Timeframe="1d", O="100", H="102", L="98", C=str(99 + n % 3), V="1")
            for coin in ("AVAX", "BTC", "ETH", "LINK", "LTC", "SOL")]
    frames.append(dict(as_of=str(opened + timedelta(days=1)) + "T00:00:00Z", bars=bars))
(Path(sys.argv[1]) / "tape/bars.json").write_text(json.dumps(frames))
PY
(
    cd "$stage"
    for pass in first restart; do
        /usr/bin/env -i ./gelt-shadow-fleet -mode live-forward -spine -manifests manifests \
            -state state -tape tape/bars.json > "$work/$pass"
    done
    cmp "$work/first" "$work/restart"
    python3 -IS - <<'PY'
import json
from pathlib import Path
data = json.loads(Path("state/forward/current/fleet.export.json").read_bytes())
assert {b["strategy_id"]: b["Bars"] for b in data["Fleet"]} == {"btc-daily": 6, "eth-daily": 6}
PY
)
python3 -IS ops/fleet/healthcheck.py --shadow-root "$stage"
echo 'fleet ops fixtures PASS'
