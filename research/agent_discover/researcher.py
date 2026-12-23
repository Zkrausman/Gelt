"""Small, closed vocabulary for both sides of the offline researcher exchange."""
import re

from research.factory import generator
from research.factory.ledger import decode, digest, encode, identity
from research.factory.projection import SHA, read

ARXIV = re.compile(r"https://arxiv\.org/abs/[0-9]{4}\.[0-9]{4,5}")
TOPICS = {"reversion", "momentum", "trend", "risk"}
TOKEN = re.compile("[a-z][a-z0-9_]{0,63}")


class Rejected(ValueError):
    """Only constant, safe messages from the discovery checks."""


def require(ok, reason):
    if not ok:
        raise Rejected(reason)


def brief(path, pin, meta, projection):
    """A custodian supplies the pinned, redacted sidecar. Never forward source text."""
    raw = read(path, 32768)
    require(digest(raw) == pin, "invalid evidence pin")
    data = decode(raw)
    require(set(data) == {"schema", "projection", "start", "validation", "end", "regime",
                          "volatility", "corpus", "paper2agent_sha256"}
            and data["schema"] == "gelt.train-val-diagnostics.v1"
            and data["projection"] == projection
            and all(data[k] == meta[k] for k in ("start", "validation", "end"))
            and data["regime"] in ("range", "trend", "mixed")
            and data["volatility"] in ("low", "normal", "high")
            and SHA.fullmatch(data["paper2agent_sha256"]), "invalid Train+Validation evidence")
    papers = data["corpus"]
    require(type(papers) is list and 1 <= len(papers) <= 32, "invalid corpus size")
    refs = {}
    for row in papers:
        require(set(row) == {"canonical_url", "topic"} and ARXIV.fullmatch(row["canonical_url"])
                and row["topic"] in TOPICS and row["canonical_url"] not in refs,
                "invalid corpus reference")
        refs[row["canonical_url"]] = row["topic"]
    refs["paper2agent:sha256:" + data["paper2agent_sha256"]] = "risk"
    return dict(schema="gelt.research-brief.v1", evidence_sha256=pin, timeframe=meta["timeframe"],
                symbols=sorted(meta["trainval"]), references=refs,
                regime=data["regime"], volatility=data["volatility"], partition="TRAIN_VALIDATION")


def local(request):
    """Fixed, deterministic baseline. No ranking or access to the source files."""
    refs = request["references"]
    risk = next(k for k in refs if k.startswith("paper2agent:"))
    rows = []
    family = list(generator.grammar())
    # Extend only when the brief supplies a trend reference. Preserve the
    # original three hypotheses for existing momentum/reversion briefs.
    if "trend" in refs.values():
        family.extend(generator.grammar_v52(request["timeframe"]))
    for row in family:
        p = row["packet"]
        topic = {"momentum_rotation": "momentum", "regime_trend_filter": "trend",
                 "donchian_breakout_vol": "trend"}.get(p["feature"], "reversion")
        choices = sorted(k for k in refs if refs[k] == topic)
        require(choices, "missing topic citation")
        p["timeframe"] = request["timeframe"]
        p["target_vol_bps"] = {"low": 125, "normal": 100, "high": 75}[request["volatility"]]
        row["citations"] = [choices[0], risk]
        row["rationale"] += " Test this mechanism in the " + request["regime"] + " regime."
        rows.append(row)
    return dict(brief_sha256=identity(request), proposals=rows)


def validate(response, request):
    require(type(response) is dict and set(response) == {"brief_sha256", "proposals"}
            and response["brief_sha256"] == identity(request), "response does not match brief")
    rows = response["proposals"]
    require(type(rows) is list and 3 <= len(rows) <= 8, "expected 3 to 8 proposals")
    seen = set()
    for row in rows:
        require(type(row) is dict and set(row) - {"requires"} == {"packet", "rationale", "citations"},
                "invalid proposal fields")
        why, refs, needs = row["rationale"], row["citations"], row.get("requires", [])
        require(type(why) is str and why.isprintable() and 20 <= len(why.strip()) <= 1024
                and len(why.split()) >= 4, "economic rationale required")
        require(type(refs) is list and 1 <= len(refs) <= 8 and all(
            type(x) is str and x in request["references"] for x in refs)
            and len(set(refs)) == len(refs) and any(ARXIV.fullmatch(x) for x in refs),
            "expected approved corpus citation")
        require(type(needs) is list and len(needs) <= 8 and all(
            type(x) is str and TOKEN.fullmatch(x) for x in needs)
            and len(set(needs)) == len(needs), "invalid primitive request")
        # Even a gap receipt must describe a valid base packet. An unavailable
        # operation belongs in requires, never in an executable rule.
        packet = generator.compile_rule(row["packet"])
        require(packet["timeframe"] == request["timeframe"]
                and set(generator.symbols(packet)) <= set(request["symbols"]),
                "proposal outside projection")
        key = identity(packet)
        require(key not in seen, "duplicate packet")
        seen.add(key)
    raw = b"".join(map(encode, rows))
    require(len(raw) <= 8 * 32768, "oversized proposal batch")
    return raw
