"""Synthetic Train+Val cards on stdin. Never score, fetch or register a batch."""
import argparse
from datetime import date
from pathlib import Path
import re
import sys
from urllib.parse import unquote, urlsplit

from research.factory import generator
from research.factory.ledger import decode, encode, identity
from research.intake import v5_1

LIMIT = 3 * 32768
CUTOFF = date(2025, 9, 11)
ETF = {"SPY", "QQQ", "SMH", "TLT", "GLD", "XLE"}
FIELDS = {"asset_class", "as_of", "packet", "rationale", "citations",
          "entry_cents", "turnover_year", "gross_bps", "net_bps_2x"}
TOKEN = re.compile(r"[a-z][a-z0-9_]{0,63}")
# Frozen economic signatures, independent of citation, venue, costs and sleeve size.
# Batch 5 monitored BTC returns and introduced no additional trading rule.
HISTORY = {
    3: "sma20_100 ema6_95 brk150 donchian55_20 rsi14 rsi14_stop35 log100 log150 blend8 blend8_rv20",
    4: "hourly donchian24_12 rotation mix overlay ab",
    5: "regime_decay btc_buy_hold",
    6: "regime_trend_filter donchian_breakout_vol pairs_spread_reversion",
    7: "spy buy_hold_spy etf_rotation20 crypto_breakout55_20",
    8: "macro6_20 macro6_60 macro6_120 macro6_20g macro6_60g macro6_120g "
       "donchian20_10 donchian30_15 donchian55_20",
    9: "barbell_225_225 barbell_500",
    10: "barbell_500_robustness",
    11: "defensive60 defensive120 ema20_50 vol40",
    12: "pullback_etf safe_haven_tlt_gld crypto_dip_mr",
    13: "pullback_etf pullback_etf_robustness",
    14: "defensive_regime_gld_tlt_xle macro6_dual_60_120 macro6_lowvol_60",
    15: "crypto_donchian_80_30 crypto_55_20_volcap crypto_dual_30_90_mom",
    16: "joint_downside joint_downside_etf joint_downside60 joint_downside_etf60",
    17: "decorrelation spy_decorrelation momentum20 decorrelation20 spy_decorrelation20",
    18: "volcap_lowvol_plateau crypto_55_20_volcap_macro6_lowvol_60 "
        "crypto_44_16_volcap crypto_66_24_volcap macro6_lowvol_96 macro6_lowvol_120 macro6_lowvol_144",
    19: "maker_crisis_alpha maker_limit maker_limit_volcap crypto_55_20_volcap_maker "
        "crypto_55_20_volcap_maker_limit crisis_vol_target crisis_vol_targeted "
        "macro6_lowvol_60_crisis macro6_lowvol_60_vol_target macro6_lowvol_60_crisis_vol_target",
    20: "spyscale_barbell_plateau spyscale_barbell barbell500_spyscale "
        "spy_vol_scaled_macro6_lowvol_60 macro6_lowvol_60_spyscale "
        "volcap_lowvol_spyscale crypto_55_20_volcap_spy_vol_scaled_macro6_lowvol_60 "
        "crypto_55_20_volcap_macro6_lowvol_60_spyscale",
    22: "crypto_55_chandelier_volcap 55_chandelier_volcap chandelier_volcap "
        "crypto_55_range_trail_volcap macro6_lowvol_hyst5 macro6_lowvol_hysteresis5 "
        "macro6_lowvol_hyst5_defensive macro6_lowvol_hyst5_fallback "
        "macro6_lowvol_hyst5_defensive_fallback chandelier_hysteresis "
        "crypto_55_chandelier_volcap_macro6_lowvol_hyst5",
    23: "crypto_55_20_volcap_btcgate btc_macro_trend_gate "
        "barbell500_invvol_bounded barbell500_inverse_vol_bounded "
        "barbell500_bounded_inverse_vol btcgate_invvol "
        "crypto_55_20_volcap_btcgate_macro6_lowvol_60 "
        "crypto_55_20_volcap_btcgate_barbell500_invvol_bounded",
    24: "dd_throttle drawdown_throttle sleeve_dd_throttle sleeve_drawdown_throttle "
        "barbell500_dd_throttle crypto_55_20_volcap_dd_throttle macro6_lowvol_60_dd_throttle "
        "crypto_55_20_volcap_macro6_lowvol_60_dd_throttle",
    25: "bond_equity_cross252_monthly bond_equity_cross252 own_momentum252_monthly "
        "qqq_tlt_own_momentum252_monthly",
}
TESTED = {name.replace("_", "") for group in HISTORY.values() for name in group.split()}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def historical(packet, asset):
    feature = packet["feature"].replace("_", "")
    window = packet["window"]
    if feature in TESTED or feature.removeprefix("crypto") in TESTED:
        return True
    if re.fullmatch(r"crypto5520volcapbtcgate(?:sma)?(?:80|90|100|110|120)", feature):
        return True
    if re.fullmatch(r"barbell500(?:inv|inverse)volbounded(?:16|18|20|22|24)", feature):
        return True
    if re.fullmatch(r"(?:sleeve|barbell500|crypto5520volcap|macro6lowvol60)?"
                    r"(?:dd|drawdown)throttle(?:640|720|800|880|960)(?:bp|bps)?", feature):
        return True
    if feature.removeprefix("crypto") == "momentum" and asset == "crypto":
        return window == 20 and packet["timeframe"] == "1d"
    if re.fullmatch(r"(?:crypto)?(?:breakout|donchian(?:channel)?)(?:2010|2412|3015|5520|8030)", feature):
        return True
    if feature in {"momentumrotation", "macro6", "etfrotation", "macro6momentum"}:
        if asset == "etf":
            return window in (20, 60, 120)
        return window == 30 and packet["top_k"] == 2 and packet["timeframe"] == "1d"
    if feature in {"donchian", "donchianchannel", "breakout", "cryptobreakout", "cryptodonchian"}:
        return window in (20, 24, 30, 55, 80)
    return feature in {"emacross", "smacross"} and window in (6, 20)


def check_text(value):
    require(type(value) is str and value.isascii() and value.isprintable(), "invalid text")
    # ISO week dates can name the cutoff without a calendar month or day.
    require(not re.search(r"\d{4}[-_]?[Ww]\d{2}", value), "use calendar dates")
    # Reject ambiguous day/month ordering rather than inferring a locale.
    require(not re.search(r"(?<!\d)\d{1,2}[-_./]\d{1,2}[-_./]\d{4}(?!\d)", value),
            "use year-first dates")
    require(not re.search(r"(?i)\b(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)"
                          r"[a-z]*[ ,.-]+(?:\d{1,2}[ ,.-]+)?\d{4}\b", value),
            "use numeric dates")
    for year, month, day in re.findall(r"(\d{4})[-_./](\d{1,2})[-_./](\d{1,2})", value):
        require(date(int(year), int(month), int(day)) < CUTOFF, "cutoff")
    for year, month, day in re.findall(r"(\d{4})(\d{2})(\d{2})", value):
        require(date(int(year), int(month), int(day)) < CUTOFF, "cutoff")


def citation(url):
    check_text(url)
    require(len(url) <= 2048 and " " not in url and "\\" not in url, "invalid citation")
    parsed = urlsplit(url)
    require(parsed.scheme == "https" and parsed.hostname and parsed.username is None
            and parsed.port in (None, 443) and "." in parsed.hostname
            and all(re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", part)
                    for part in parsed.hostname.split(".")), "invalid citation")
    decoded = unquote(url, errors="strict")
    require("%" not in decoded, "ambiguous encoding")
    check_text(decoded)


def rule(packet, asset):
    require(type(packet) is dict and packet.keys() == (
        v5_1.FIXED.keys() | v5_1.BOUNDS.keys() | {"symbols", "feature", "timeframe"}),
        "invalid packet shape")
    require(packet["schema"] == generator.V51 and packet["venue"] == "alpaca"
            and packet["position"] == "LONG" and packet["timeframe"] in ("1d", "1h"),
            "invalid packet profile")
    for key in ("feature", "stop", "cash", "sizing"):
        check_text(packet[key])
        require(TOKEN.fullmatch(packet[key]), "invalid primitive")
    for key, (low, high) in v5_1.BOUNDS.items():
        require(type(packet[key]) is int and low <= packet[key] <= high, "invalid parameter")
    symbols = packet["symbols"]
    universe = ETF if asset == "etf" else v5_1.UNIVERSE
    require(type(symbols) is list and symbols and all(type(s) is str and s in universe for s in symbols)
            and len(set(symbols)) == len(symbols) and packet["top_k"] <= min(2, len(symbols)),
            "invalid universe or slot count")
    require(not historical(packet, asset), "tested signature")
    packet = dict(packet, symbols=sorted(symbols))
    missing = generator.primitives(packet)
    if asset == "etf":
        missing.append("etf_universe")
    elif packet["feature"] in generator.FEATURES:
        # Even an unsupported stop must not mask malformed known feature parameters.
        generator.compile_rule(dict(packet, **v5_1.FIXED))
    if not missing:
        packet = generator.compile_rule(packet)
    return packet, sorted(set(missing))


def validate(card):
    require(type(card) is dict and card.keys() - {"requires"} == FIELDS and len(encode(card)) <= 32768,
            "invalid card shape or size")
    asset = card["asset_class"]
    require(asset in ("crypto", "etf"), "invalid asset class")
    check_text(card["as_of"])
    require(re.fullmatch(r"\d{4}-\d{2}-\d{2}", card["as_of"])
            and date.fromisoformat(card["as_of"]) < CUTOFF, "invalid as_of")
    check_text(card["rationale"])
    require(card["rationale"].strip(), "missing rationale")
    urls = card["citations"]
    require(type(urls) is list and urls, "missing citations")
    for url in urls:
        citation(url)
    packet, missing = rule(card["packet"], asset)
    needs = card.get("requires", [])
    require(type(needs) is list, "invalid requirements")
    for name in needs:
        check_text(name)
        require(TOKEN.fullmatch(name), "invalid requirement")
        require(not historical(dict(packet, feature=name), asset), "tested signature")
    for key in ("entry_cents", "turnover_year", "gross_bps", "net_bps_2x"):
        require(type(card[key]) is int, "integer units required")
    floor, cap, entry, exit_fee, hurdle = (
        (15000, 30, 15, 25, 150) if asset == "crypto" else (10000, 60, 5, 5, 1))
    slots = max(1, packet["top_k"])
    require(0 <= card["turnover_year"] <= cap, "turnover cap")
    require(floor <= card["entry_cents"] and
            slots * card["entry_cents"] * (10000 + 2 * entry) <= 45000 * 10000,
            "entry floor or account budget")
    net = card["gross_bps"] - 2 * (entry + exit_fee)
    require(net == card["net_bps_2x"] and net >= hurdle, "2x cost survival")
    row = dict(packet=packet, citations=sorted(set(urls)), rationale=card["rationale"])
    if needs:
        row["requires"] = sorted(set(needs))
    return row, sorted(set(missing + needs))


def screen(raw):
    require(len(raw) <= LIMIT, "oversized input")
    try:
        cards = decode(raw)
    except ValueError:
        cards = [decode(line) for line in raw.splitlines()]
        require(all(type(c) is dict for c in cards), "expected JSONL objects")
    if type(cards) is dict:
        cards = [cards]
    require(type(cards) is list and 1 <= len(cards) <= 3, "expected one to three cards")
    rows = {}
    for card in cards:
        proposal, missing = validate(card)
        key = identity(proposal["packet"])
        require(key not in rows, "duplicate rule")
        rows[key] = (proposal, missing)
    proposals, gaps, ids = [], [], []
    for key, (row, missing) in sorted(rows.items()):
        if missing:
            gaps.append(dict(sha256=key, proposal_sha256=identity(row),
                             missing=missing, citations=row["citations"]))
        else:
            proposals.append(row)
            ids.append(key)
    return proposals, gaps, ids


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, type=Path, help="new output directory")
    args = parser.parse_args(argv)
    try:
        proposals, gaps, ids = screen(sys.stdin.buffer.read(LIMIT + 1))
        args.out.mkdir(mode=0o700)
        for name, rows in (("missing_primitives", gaps), ("proposals", proposals)):
            with (args.out / (name + ".jsonl")).open("xb") as stream:
                stream.write(b"".join(map(encode, rows)))
        sys.stdout.buffer.write(encode(dict(status="NOT_QUALIFIED", proposal_ids=ids,
                                            missing=len(gaps), tier3_locked=True)))
    except (ValueError, RecursionError, OSError):
        parser.error("invalid synthetic batch or unavailable output directory")


if __name__ == "__main__":
    main()
