"""Bounded hypothesis intake. No inference, paper retrieval or agent invocation."""
from contextlib import closing
import sqlite3

from research.intake import v5_1, v5_2
from .ledger import decode, digest, encode, identity
from .projection import read

V5 = "crypto-rules/v5"
V51 = "crypto-rules/v5.1"
V52 = v5_2.FIXED["schema"]
KINDS = {"sma_cross", "ema_cross", "donchian_channel", "rsi14", "atr_breakout"}
FEATURES = {"bollinger_reversion", "keltner_reversion", "momentum_rotation"}


def grammar():
    """Three fixed economic hypotheses, never a search over observed winners."""
    for feature, symbols, rationale in (
        ("bollinger_reversion", ["BTC/USD"], "Temporary liquidity shocks may reverse toward the rolling mean."),
        ("keltner_reversion", ["ETH/USD"], "Range-scaled dislocations may revert after aggressive flow subsides."),
        ("momentum_rotation", list(v5_1.UNIVERSE), "Persistent cross-asset flows may favor recent positive leaders."),
    ):
        rotate = feature == "momentum_rotation"
        packet = dict(v5_1.FIXED, symbols=symbols, timeframe="1d", feature=feature,
                      window=20, top_k=2 if rotate else 0, band_mult_bps=0 if rotate else 20000,
                      target_vol_bps=100, atr_period=14, atr_mult_bps=30000)
        yield dict(packet=packet, rationale=rationale, citations=["docs/specs/FLEET-638.md#rule-and-frame-contract"])


def grammar_v52(timeframe):
    """Separate opt-in family. Never change a previously frozen default batch."""
    for feature, assets, rationale in (
        (v5_2.REGIME, list(v5_2.UNIVERSE),
         "Relative strength may persist when benchmark trend and volatility support risk."),
        (v5_2.CHANNEL, list(v5_2.UNIVERSE),
         "Range breakouts may persist when directional flows exceed prior liquidity."),
        (v5_2.PAIRS, ["ETH/USD", "BTC/USD"],
         "Relative dislocations between correlated assets may revert as liquidity returns."),
    ):
        packet = dict(v5_2.FIXED, symbols=assets, timeframe=timeframe, feature=feature,
                      window=20, atr_period=14, atr_mult_bps=30000, target_vol_bps=100,
                      band_mult_bps=20000 if feature == v5_2.PAIRS else 0,
                      top_k=2 if feature == v5_2.REGIME else 0,
                      vol_cap_bps=500 if feature == v5_2.REGIME else 0)
        yield dict(packet=compile_rule(packet), rationale=rationale,
                   citations=["docs/specs/FLEET-647.md#feature-definitions"])


def corpus_rows(path, limit, batch):
    # The registry stores provenance and blocker tags, not executable packets.
    with closing(sqlite3.connect(path.resolve().as_uri() + "?mode=ro&immutable=1", uri=True)) as db:
        if db.execute("PRAGMA user_version").fetchone() != (1,):
            raise ValueError("unsupported corpus")
        linked = set()
        for proposal in batch:
            key = proposal.get("corpus_id")
            if key is None:
                continue
            if type(key) is not str or not key.strip():
                raise ValueError("invalid corpus reference")
            paper = db.execute("""SELECT canonical_url,stage,blocker_tags_json FROM papers
                                  WHERE paper_id=? AND duplicate_of IS NULL""", (key,)).fetchone()
            if not paper or paper[0] not in proposal["citations"]:
                raise ValueError("unmatched corpus citation")
            if paper[1] == "not_representable":
                proposal["requires"] = proposal.get("requires", []) + (
                    decode(paper[2].encode()) or ["packet_required"])
            linked.add(key)
        rows = db.execute("""SELECT paper_id,canonical_url,blocker_tags_json FROM papers
                            WHERE duplicate_of IS NULL AND stage='not_representable'
                            ORDER BY paper_id LIMIT ?""", (limit,))
        for key, url, tags in rows:
            if key not in linked:
                yield dict(corpus_id=key, citations=[url], missing=decode(tags.encode()) or ["packet_required"])


def check_v5(p):
    keys = set("schema venue symbol timeframe position cash min_hold_hours cooldown_hours "
               "session_utc_start session_utc_end atr_period atr_trail_mult_bps signals".split())
    if (set(p) != keys or p["schema"] != V5 or p["venue"] != "alpaca" or
            p["symbol"] not in v5_1.UNIVERSE or p["timeframe"] not in ("1h", "1Hour")
            or p["position"] != "LONG" or p["cash"] != "zero"):
        raise ValueError("invalid v5 shadow profile")
    for k in keys - {"schema", "venue", "symbol", "timeframe", "position", "cash", "signals"}:
        if type(p[k]) is not int or not 0 <= p[k] < 2**63:
            raise ValueError("invalid hourly parameter")
    atr, trail, signals = p["atr_period"], p["atr_trail_mult_bps"], p["signals"]
    if (max(p["session_utc_start"], p["session_utc_end"]) > 23 or
            (atr and not 7 <= atr <= 72) or (trail and (not atr or not 5000 <= trail <= 100000))
            or type(signals) is not list or not 1 <= len(signals) <= 8):
        raise ValueError("invalid session, stop or votes")
    seen = set()
    for s in signals:
        if type(s) is not dict or set(s) != {"kind", "n", "m"}:
            raise ValueError("invalid vote")
        k, n, m = s["kind"], s["n"], s["m"]
        if (k not in KINDS or type(n) is not int or type(m) is not int or not 1 <= n <= 365
                or (k, n, m) in seen or not {
                    "rsi14": n < m <= 100, "sma_cross": n < m <= 365, "ema_cross": n < m <= 365,
                    "atr_breakout": atr > 0 and 1 <= m <= 100000,
                    "donchian_channel": 1 <= m <= n}[k]):
            raise ValueError("invalid or duplicate vote")
        seen.add((k, n, m))
    return dict(p, timeframe="1h", signals=sorted(signals, key=encode))


def compile_rule(p):
    if type(p) is not dict:
        raise ValueError("expected rule object")
    if p.get("schema") == V52:
        return v5_2.compile_v52(encode(p))
    if p.get("schema") == V51:
        return v5_1.compile_v51(encode(p))
    return check_v5(p)


def primitives(p):
    if type(p) is not dict or p.get("schema") not in (V5, V51, V52):
        raise ValueError("unsupported schema")
    if p["schema"] in (V51, V52):
        features = FEATURES if p["schema"] == V51 else {v5_2.REGIME, v5_2.CHANNEL, v5_2.PAIRS}
        return [str(p[k]) for k, allowed in (("feature", features), ("sizing", {"rv20"}),
                                              ("stop", {"atr_trail"}), ("cash", {"zero"}))
                if k in p and p[k] not in allowed]
    return ([s["kind"] for s in p["signals"] if s["kind"] not in KINDS] +
            (["dated_carry"] if p.get("cash") == "dated" else []))


def intake(proposals, corpus, limit):
    if not 3 <= limit <= 8:
        raise ValueError("max-candidates must be 3..8")
    if proposals is None:
        batch = list(grammar())
    else:
        raw = read(proposals, 8 * 32768)
        batch = [decode(line) for line in raw.splitlines()]
    if not 3 <= len(batch) <= limit:
        raise ValueError("expected 3..max-candidates hypotheses")
    for row in batch:
        if (type(row) is not dict or set(row) - {"packet", "rationale", "citations", "requires", "corpus_id"}
                or not isinstance(row.get("rationale"), str) or not row["rationale"].strip()
                or type(row.get("citations")) is not list or not row["citations"]
                or any(type(x) is not str or not x.strip() for x in row["citations"])
                or type(row.get("requires", [])) is not list):
            raise ValueError("invalid hypothesis or missing provenance")
        if "corpus_id" in row and (not corpus or not row["corpus_id"]):
            raise ValueError("corpus snapshot required")
    original = list(map(identity, batch))
    candidates, missing, seen = [], [], set()
    gaps = list(corpus_rows(corpus, limit, batch)) if corpus else []
    for row, pin in zip(batch, original):
        p = row["packet"]
        needs = sorted(set(primitives(p) + row.get("requires", [])))
        if any(not isinstance(x, str) or not x.strip() for x in needs):
            raise ValueError("invalid primitive")
        if needs:
            missing.append(dict(proposal_sha256=pin, missing=needs, citations=row["citations"]))
            continue
        packet = compile_rule(p)
        key = identity(packet)
        if key in seen:
            raise ValueError("duplicate candidate")
        seen.add(key)
        candidates.append(dict(sha256=key, proposal_sha256=pin, packet=packet,
                               rationale=row["rationale"], citations=row["citations"]))
    missing.extend(gaps)
    return candidates, missing, len(batch)


def symbols(p):
    return p["symbols"] if p["schema"] in (V51, V52) else [p["symbol"]]


def cost(symbol):
    if symbol not in v5_1.UNIVERSE:
        raise ValueError("no cost evidence")
    return 25 if symbol in ("BTC/USD", "ETH/USD") else 50


def candidate_manifest(packet):
    """Pure schema fixture. The discovery CLI never publishes these bytes."""
    p = compile_rule(packet)
    raw = encode(dict(version=1, strategy_id="factory-" + identity(p)[:32],
                      fee_bps=max(map(cost, symbols(p))), slippage_bps=0,
                      starting_cash="10000", rules=[p]))
    return raw, digest(raw)


def small_profile(venue, top_k):
    """Research assumptions only. Never a broker or executable rules packet."""
    from research.datalake import alpaca_etf as etf

    if type(top_k) is not int or not 1 <= top_k <= 2:
        raise ValueError("small account supports one or two sleeves")
    gross, reserve = 500, 50
    common = dict(schema="gelt.small-account.research.v1", starting_cash=str(gross),
                  cash_reserve_usd=str(reserve), deployable_usd=str(gross-reserve),
                  top_k=top_k, sleeve_usd=str((gross-reserve)//top_k), timeframe="1d",
                  lookback_sessions=20, min_hold_sessions=1, venue=venue,
                  tier3_locked=True, owner_btc_floor="0.000207247", research_only=True)
    if venue == etf.VENUE:
        return dict(common, assets=list(etf.SYMBOLS), fractional=True, max_switches_year=60,
                    entry_bps=[5, 10, 15], exit_bps=[5, 10, 15])
    if venue == "coinbase":
        majors = ["BTC/USD", "ETH/USD"]
        return dict(common, assets=majors, spot_only=True, max_round_trips_year=30,
                    min_net_bps_2x=150, entry_model="maker_first", exit_model="emergency_taker",
                    entry_bps=[15, 30, 45], exit_bps=[25, 50, 75],
                    shadow_research_only=sorted(set(v5_1.UNIVERSE) - set(majors)))
    raise ValueError("unsupported small account venue")


def small_manifest(venue, top_k, selected):
    """One asset per occupied slot. Omitted slots are cash."""
    profile = small_profile(venue, top_k)
    if (type(selected) is not list or len(selected) > top_k
            or any(s not in profile["assets"] for s in selected) or len(set(selected)) != len(selected)):
        raise ValueError("invalid concentrated sleeve")
    sleeves = [dict(symbol=s, budget_usd=profile["sleeve_usd"]) for s in selected]
    unused = (top_k-len(sleeves))*int(profile["sleeve_usd"])
    return dict(profile=profile, profile_sha256=identity(profile), sleeves=sleeves,
                cash_usd=str(int(profile["cash_reserve_usd"]) + unused))
