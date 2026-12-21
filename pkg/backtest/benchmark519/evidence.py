"""Offline adapters for the unmodified qualification and replay CLIs."""
import json
import os
import subprocess
from datetime import timedelta
from hashlib import sha256
from pathlib import Path

DAY = timedelta(days=1)


def stamp(day):
    return day.isoformat() + "T00:00:00Z"


def encode(obj):
    return json.dumps(obj, separators=(",", ":")).encode()


def digest(raw):
    return sha256(raw).hexdigest()


def adapters(out, datasets):
    env = dict(os.environ, GOPROXY="off", GOTELEMETRY="off")
    # CLI plan must be under the checkout. Use the checked-in diagnostic plan.
    path = Path(__file__).with_name("diagnostic.json").relative_to(Path.cwd())
    raw = path.read_bytes()
    manifest = json.loads(Path("cmd/gelt-books-fixture/testdata/manifest.json").read_bytes())
    manifest.update(cadence="1d", tape_origin="native-local-offline-only")
    fixed, *packets = manifest["strategies"]
    results = {}
    for symbol, bars in datasets.items():
        rows, tape = [], []
        for day, bar in sorted(bars.items()):
            end = stamp(day + DAY)
            known = end.replace("00:00:00", "00:01:00")
            values = {k: bar[k] for k in "ohlcv"}
            tape.append(dict(end=end, known_at=known, **values))
            # JSON numbers for the native gate, without a float round trip.
            fields = dict(zip(("Open", "High", "Low", "Close", "Volume"), values.values()))
            prefix = encode(dict(Start=stamp(day), End=end, known_at=known))
            rows.append(prefix[:-1] + b',' + b','.join(
                encode(k) + b':' + v.encode() for k, v in fields.items()) + b'}')
        native = encode(dict(Source="alpaca-us", Pair=symbol, Origin="native"))[:-1]
        native += b',"Rows":[' + b','.join(rows) + b']}'
        for name, reason in [("pkg/rules/testdata/btc-native.json",
                              "missing_or_invalid_bar" if symbol == "BTC/USD" else "invalid_native_tape"),
                             ("research/intake/momentum.json", "native_config_required"),
                             ("research/intake/roc.json", "native_config_required")]:
            result = subprocess.run(["go", "run", "./cmd/gelt-qualify", name, str(path),
                                     digest(raw), digest(native)], input=native, capture_output=True, env=env)
            receipt = json.loads(result.stdout)
            if (result.returncode != 1 or receipt["Status"] != "NOT_PROVED"
                    or receipt["Reason"] != reason):
                raise ValueError(receipt["Reason"])
            results[symbol + ":" + name] = receipt
        if symbol != "BTC/USD":
            continue
        source = out / "daily.json"
        source.write_bytes(encode(tape))
        for entry in [*packets, fixed]:
            if "packet_path" in entry:
                packet = Path("cmd/gelt-books-fixture/testdata", entry["packet_path"]).resolve()
                entry["packet_path"] = os.path.relpath(packet, out)
            manifest["strategies"] = [entry]
            config = out / "manifest.json"
            config.write_bytes(encode(manifest))
            run = subprocess.run(["go", "run", "./cmd/gelt-books-fixture", "--manifest",
                                  str(config), "--tape", str(source)], capture_output=True, env=env)
            if entry == fixed:
                run.check_returncode()
                json.loads(run.stdout)
                (out / "lifecycle.json").write_bytes(run.stdout)
                results["lifecycle_sha256"] = digest(run.stdout)
            elif run.returncode != 1 or b"tape rights mismatch" not in run.stderr:
                raise ValueError("unexpected packet replay result")
            else:
                results[entry["strategy_id"]] = "tape rights mismatch"
    (out / "gates.json").write_bytes(encode(results))
