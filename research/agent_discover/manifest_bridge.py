"""Closed, offline JSON interface to the Train+Val barbell evaluator."""
from decimal import Decimal
import re

from research.factory.ledger import decode, digest, encode

SCHEMA = "gelt.barbell.candidate.v1"
VARIANTS = ("etf_variant", "crypto_variant", "allocator")
ALLOWED = frozenset({
    ("macro6_120d", "donchian_55_20", "fixed"),
    ("macro6_120d", "volcap_55_20", "fixed"),
    ("macro6_lowvol_60", "volcap_55_20", "fixed"),
    ("macro6_lowvol_60", "volcap_55_20", "invvol"),
    ("macro6_lowvol_60", "volcap_55_20", "spyscale"),
    ("macro6_trend200", "volcap_55_20", "fixed"),
    ("macro6_trend200", "volcap_55_20", "invvol"),
    ("macro6_skew252_monthly", "volcap_55_20", "fixed"),
    ("macro6_skew252_monthly", "volcap_55_20", "invvol"),
    ("macro6_120d", "volcap_55_20", "invvol"),
    ("macro6_120d", "donchian_55_20", "invvol"),
    ("macro6_120d", "volcap_55_20", "fixed_25bp"),
    ("macro6_lowvol_60", "volcap_55_20", "fixed_25bp"),
    ("macro6_monthmin_veto", "volcap_55_20", "fixed"),
    ("macro6_monthmin_veto", "volcap_55_20", "invvol"),
})
DECIMALS = {"hard_floor_usd": "425.00", "peak_dd_pct": "0.15"}
PINS = {"etf_tape_sha256", "crypto_tape_sha256"}
REQUIRED = {"schema", "candidate", "split", *VARIANTS, *DECIMALS,
            "enforce_breaker", "cost_multipliers"}
NUMBER = re.compile(r"(?:0|[1-9][0-9]*)(?:\.[0-9]+)?")


def validate_manifest(value):
    """Validate a complete wire object, returning its economic signature."""
    if type(value) is not dict or value.keys() - PINS != REQUIRED:
        raise ValueError("unexpected manifest fields")
    if value["schema"] != SCHEMA or value["split"] != "trainval":
        raise ValueError("invalid schema or split")
    name = value["candidate"]
    if type(name) is not str or not name.strip() or not name.isprintable():
        raise ValueError("invalid candidate ID")
    choice = tuple(value[k] for k in VARIANTS)
    if not all(type(s) is str for s in choice) or choice not in ALLOWED:
        raise ValueError("unsupported barbell combination")
    if type(value["enforce_breaker"]) is not bool:
        raise ValueError("expected explicit breaker mode")
    costs = value["cost_multipliers"]
    # Python considers True == 1 and 2.0 == 2.
    if (type(costs) is not list or costs != [1, 2, 3]
            or any(type(n) is not int for n in costs)):
        raise ValueError("invalid cost tiers")
    for key, pinned in DECIMALS.items():
        raw = value[key]
        if (type(raw) is not str or len(raw) > 4096 or not NUMBER.fullmatch(raw)
                or Decimal(raw) != Decimal(pinned)):
            raise ValueError("invalid decimal threshold")
    for key in PINS.intersection(value):
        pin = value[key]
        if type(pin) is not str or not re.fullmatch("[0-9a-fA-F]{64}", pin):
            raise ValueError("invalid tape digest")
    return choice


def cost_profile(doc):
    """Expected compiled report profile for an admitted economic tuple."""
    _, _, allocator = validate_manifest(doc)
    if allocator in ("invvol", "fixed_25bp"):
        return "batch23_etf_5_5_crypto_25_25_bp"
    return "legacy_etf_5_5_crypto_15_25_bp"


def build_manifest(request):
    """Expand defaults without masking explicit nulls or invalid overrides."""
    if type(request) is not dict:
        raise ValueError("expected manifest object")
    doc = {"schema": SCHEMA, "split": "trainval", "cost_multipliers": [1, 2, 3],
           **DECIMALS, **request}
    validate_manifest(doc)
    # Canonicalize equivalent exact decimals and own the nested list.
    for key in PINS.intersection(doc):
        doc[key] = doc[key].lower()
    return dict(doc, **DECIMALS, cost_multipliers=[1, 2, 3])


def emit(request):
    """Produce one complete JSON document including its canonical newline."""
    return encode(build_manifest(request))


def manifest_files(requests):
    """One comparison per tuple, regardless of labels, mode or input pins."""
    if type(requests) is not list or not 1 <= len(requests) <= len(ALLOWED):
        raise ValueError(f"expected one to {len(ALLOWED)} manifest requests")
    names, choices, files = set(), set(), {}
    for request in requests:
        raw = emit(request)
        # Bind uniqueness and file identity to the actual evaluator bytes.
        doc = decode(raw)
        choice = validate_manifest(doc)
        if choice in choices or doc["candidate"] in names:
            raise ValueError("duplicate barbell candidate")
        choices.add(choice)
        names.add(doc["candidate"])
        files["barbell-" + digest(raw) + ".json"] = raw
    return dict(sorted(files.items()))
