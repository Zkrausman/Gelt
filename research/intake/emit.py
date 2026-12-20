"""Validate one crypto-rules/v1 envelope on stdin. Emit only complete packets."""
import datetime
import json
import math
import re
import sys
from urllib.parse import urlsplit


def require(ok, path, reason="invalid"):
    if not ok:
        raise ValueError(f"{path}: {reason}")


def unique(pairs):
    seen = set()
    for key, _ in pairs:
        require(key.lower() not in seen, key, "duplicate")
        seen.add(key.lower())
    return dict(pairs)


def inspect(value, path=""):
    if isinstance(value, dict):
        for key, item in value.items():
            field = f"{path}.{key}" if path else key
            require(key.lower() != "agent_prompt", field, "forbidden")
            inspect(item, field)
    elif isinstance(value, list):
        for i, item in enumerate(value):
            inspect(item, f"{path}[{i}]")
    elif isinstance(value, (float, int)):
        require(math.isfinite(value), path, "non-finite")
    elif isinstance(value, str):
        require("agent_review" not in value.lower(), path, "forbidden")


def fields(obj, path, names, **fixed):
    require(isinstance(obj, dict), path)
    for key in sorted(obj.keys() - names.split() - fixed.keys()):
        raise ValueError(f"{path}.{key}: unknown")
    for key, expected in fixed.items():
        value = obj.get(key)
        require(type(value) is type(expected) and value == expected, f"{path}.{key}")


def group(obj, path, signal):
    fields(obj, path, "logical_op conditions", asset_class="CRYPTO",
           intraday_only=False, signal=signal)
    require(obj.get("logical_op") in ("AND", "OR"), path + ".logical_op")
    conditions = obj.get("conditions")
    require(isinstance(conditions, list) and conditions, path + ".conditions")
    for i, c in enumerate(conditions):
        field = f"{path}.conditions[{i}]"
        fields(c, field, "operator threshold", feature_key="close_return")
        require(c.get("operator") in (">", "<", "==", ">=", "<=", "!="), field + ".operator")
        require(type(c.get("threshold")) in (int, float), field + ".threshold")


def validate(envelope):
    require(isinstance(envelope, dict), "envelope")
    inspect(envelope)
    p = envelope.get("packet")
    fields(p, "packet", "strategy_id revision source_url pinpoint hypothesis invalidation "
           "expires_at rights completed_bar known_at feature entry exit",
           venue="alpaca", symbol="BTC/USD", cadence="1h", session="24x7")
    for key in ("source_url", "pinpoint", "hypothesis", "invalidation", "strategy_id", "expires_at"):
        value = p.get(key)
        require(isinstance(value, str) and value.strip(), "packet." + key, "required")
    require(re.fullmatch(r"[a-z][a-z0-9._-]{0,63}", p["strategy_id"]), "packet.strategy_id")
    rev = p.get("revision")
    require(type(rev) is int and 1 <= rev < 2**32, "packet.revision")
    source = p["source_url"]
    try:
        url = urlsplit(source)
        valid = (source.lower().startswith("https://") and url.hostname and url.username is None
                 and not re.search(r"[\s\\\x00-\x1f\x7f]", source)
                 and not re.search(r"%(?![0-9A-Fa-f]{2})", url.path) and not re.search(r"%(?![0-9A-Fa-f]{2})", url.fragment)
                 and not re.search(r'[%"<>^|`{}]', url.netloc))
        _ = url.port
    except ValueError:
        valid = False
    require(valid, "packet.source_url")
    expiry = p["expires_at"]
    try:
        require(re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}"
                             r"(?:\.[0-9]+)?(?:Z|[+-][0-9]{2}:[0-5][0-9])", expiry), "expiry")
        utc = datetime.timezone.utc
        stamp = datetime.datetime.fromisoformat(expiry.replace("Z", "+00:00")).astimezone(utc)
        require(stamp != datetime.datetime.min.replace(tzinfo=utc), "expiry")
    except (ValueError, OverflowError):
        raise ValueError("packet.expires_at: invalid") from None
    feature = p.get("feature")
    fields(feature, "packet.feature", "lookback_bars", name="close_return")
    n = feature.get("lookback_bars")
    require(type(n) is int and 1 <= n <= 8760, "packet.feature.lookback_bars")
    group(p.get("entry"), "packet.entry", "BUY")
    group(p.get("exit"), "packet.exit", "SELL")
    missing = []
    for key, options in (("rights", ("synthetic-only", "native-local-offline-only")),
                         ("known_at", ("observed_at_or_before_decision",)),
                         ("completed_bar", (True,))):
        value = p.get(key)
        if value is None or (key != "completed_bar" and isinstance(value, str) and not value.strip()):
            missing.append("packet." + key)
        else:
            require(type(value) is type(options[0]) and value in options, "packet." + key)
    if missing:
        raise ValueError("RESEARCH_ONLY missing " + ", ".join(missing))
    for key in sorted(envelope.keys() - {"packet"}):
        print("ignored annotation", json.dumps(key), file=sys.stderr)
    return {"packet": p}


if __name__ == "__main__":
    try:
        data = json.loads(sys.stdin.buffer.read().decode(), object_pairs_hook=unique)
        print(json.dumps(validate(data), allow_nan=False, sort_keys=True, separators=(",", ":")))
    except (ValueError, OverflowError, RecursionError) as exc:
        sys.exit(str(exc))
