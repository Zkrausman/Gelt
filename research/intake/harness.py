"""Run invented paper claims against the pinned FLEET-513 replay. JSONL on stdout."""
import argparse
import copy
from datetime import date
import json
import math
from pathlib import Path
import re
import subprocess
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
import batch
import emit
from feeds import Extractor

FIXTURE = Path(__file__).resolve().parent / "fixture"
PLAN_PIN = "b6fb0e53b9227d094315a62e678a5025db614aa958e66ec8d9fbaf49b7f4d852"
MAX_ATTEMPTS = 4
REFUSAL = "NOT_REPRESENTABLE"
VERSION = "fixture-v1"
REPAIRABLE = {"invalid_rules", "invalid_packet", "unsupported_profile", "invalid_schema",
              "missing_evidence", "unsupported_evidence", "invalid_source", "invalid_hypothesis",
              "citation_mismatch"}
ERRORS = REPAIRABLE | {"invalid_paper", "extractor_error", "malformed_response", "oversized_response",
                       "compiler_error", "verification_error", "no_pinned_replay"}


def encode(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


class FixtureExtractor:
    def extract(self, lead, error):
        if lead["source_id"] == "fixture:options":
            return encode(REFUSAL)
        envelope = batch.decode(batch.load("pkg/rules/testdata/btc-native.json"))
        if lead["source_id"] == "fixture:repair" and error != "invalid_rules":
            envelope["packet"]["entry"]["conditions"][0]["operator"] = "above"
        return encode(envelope)


def valid_paper(lead):
    if not isinstance(lead, dict) or not isinstance(lead.get("claims"), dict):
        return False
    for key in ("source_id", "paper_excerpt", "source_url", "pinpoint"):
        value = lead.get(key)
        if not isinstance(value, str) or not value.strip() or len(value) > 4096:
            return False
    for key, value in lead["claims"].items():
        if key in ("asset", "timeframe"):
            if not isinstance(value, str) or not value.strip():
                return False
        elif key in ("direction", "regime_sign"):
            if type(value) is not int or abs(value) > 1:
                return False
        elif key in ("lookback_bars", "max_turnover_bps", "max_drawdown_bps"):
            if type(value) is not int or value < 0:
                return False
    return True


def check_claims(claims, observed):
    # One predeclared decision, plus aggregate limits for the frozen single fold.
    failed, unknown = [], []
    for key in ("asset", "timeframe", "lookback_bars", "regime_sign", "direction"):
        if key not in claims or key not in observed:
            unknown.append(key)
        elif claims[key] != observed[key]:
            failed.append(key)
    for key, numerator, denominator in (
        ("max_turnover_bps", "gross_units", "starting_units"),
        ("max_drawdown_bps", "loss_units", "peak_units"),
    ):
        if key not in claims or not observed.get(denominator):
            unknown.append(key)
        elif observed[numerator] * 10000 > claims[key] * observed[denominator]:
            failed.append(key)
    unknown.extend(sorted(claims.keys() - {"asset", "timeframe", "lookback_bars", "regime_sign",
                                           "direction", "max_turnover_bps", "max_drawdown_bps"}))
    return dict(result="MISMATCH" if failed else "UNVERIFIABLE" if unknown else "MATCH",
                expected=claims, observed=observed, failed=failed, unknown=unknown)


def replay(directory, envelope, compiler, observed):
    packet = envelope["packet"]
    observed.update(asset=packet["symbol"], timeframe=packet["cadence"],
                    lookback_bars=packet["feature"]["lookback_bars"], config_sha256=compiler["sha256"])
    plans = batch.read_plans([(str(FIXTURE / "plan.json"), PLAN_PIN)], [])
    if compiler["sha256"] not in plans:
        return "no_pinned_replay"
    tape = batch.load(FIXTURE / "tape.json")
    if batch.digest(tape) != batch.FIXTURE_PIN:
        return "verification_error"
    receipt = batch.qualify(directory, {"compiler": compiler}, encode(envelope),
                            plans[compiler["sha256"]], tape, batch.FIXTURE_PIN)
    if receipt["Status"] not in ("PASS", "FAIL") or receipt["Source"] != "invented-fixture":
        return "verification_error"
    fold, = receipt["Folds"]
    score = fold["Strategy"]
    dd = score["MaxCloseMarkDrawdown"]
    bars = batch.decode(tape)["Rows"]
    index = fold["WarmupBars"] - 1
    decision = next(d for d in fold["Decisions"] if d["bar_index"] == index)
    if decision["timestamp"] != bars[index]["End"] or index < observed["lookback_bars"]:
        return "verification_error"
    change = bars[index]["Close"] / bars[index - observed["lookback_bars"]]["Close"] - 1
    observed.update(plan_sha256=PLAN_PIN, tape_sha256=batch.FIXTURE_PIN, bars=fold["ScoredBars"],
                    decision_at=decision["timestamp"], close_return=change,
                    regime_sign=(change > 0) - (change < 0),
                    direction={"BUY": 1, "HOLD": 0, "SELL": -1}[decision["signal"]],
                    gross_units=sum(int(f["gross_notional_units"]) for f in fold["Fills"] or []),
                    starting_units=int(score["StartingEquityUnits"]),
                    loss_units=int(dd["loss_units"]), peak_units=int(dd["peak_equity_units"]))
    return None


def translate(raw, lead, directory):
    if type(raw) is not bytes:
        return None, "malformed_response"
    if len(raw) > batch.LIMIT:
        return None, "oversized_response"
    try:
        envelope = batch.decode(raw)
    except batch.BAD_INPUT:
        return None, "malformed_response"
    if envelope == REFUSAL:
        return REFUSAL, None
    if not isinstance(envelope, dict) or envelope.keys() != {"packet"}:
        return None, "invalid_schema"
    proc = subprocess.run([directory / "compile"], input=encode(envelope), capture_output=True,
                          timeout=10, check=True)
    compiler = batch.decode(proc.stdout)
    if compiler["status"] != "ACCEPTED":
        reason = compiler.get("reason")
        return None, reason if reason in REPAIRABLE else "compiler_error"
    try:
        emit.validate(envelope)
    except batch.BAD_INPUT:
        return None, "invalid_schema"
    if any(envelope["packet"][k] != lead[k] for k in ("source_url", "pinpoint")):
        return None, "citation_mismatch"
    return (envelope, compiler), None


def attempts(lead, extractor: Extractor, directory, limit=2):
    if type(limit) is not int or not 1 <= limit <= MAX_ATTEMPTS:
        raise ValueError("invalid attempt limit")
    if not valid_paper(lead):
        yield dict(source_id="invalid-paper", paper_excerpt="[invalid input]", prompt_version=VERSION,
                   attempt=1, compiler_or_verifier_error="invalid_paper", final_status="FAILED",
                   final_output_or_not_representable=None, claim_check_result=check_claims({}, {}),
                   cost_usd=0, dataset="invented-fixture", rank=None)
        return
    error = None
    for number in range(1, limit + 1):
        output, observed, status = None, {}, "FAILED"
        try:
            raw = extractor.extract(copy.deepcopy(lead), error)
        except Exception:
            # Never propagate plugin diagnostics or give them to another paper.
            error = "extractor_error"
        else:
            try:
                translated, error = translate(raw, lead, directory)
            except (subprocess.SubprocessError, *batch.BAD_INPUT, KeyError, TypeError):
                error = "compiler_error"
            if error in REPAIRABLE and number < limit:
                status = "RETRY"
            elif not error:
                if translated == REFUSAL:
                    status = output = REFUSAL
                else:
                    output, compiler = translated
                    try:
                        error = replay(directory, output, compiler, observed)
                    except (subprocess.SubprocessError, *batch.BAD_INPUT, KeyError, TypeError, StopIteration):
                        error = "verification_error"
                    if error:
                        # Do not persist arbitrary free text from unverified packets.
                        output = None
                    else:
                        status = "SUCCESS"
        yield dict(source_id=lead["source_id"], paper_excerpt=lead["paper_excerpt"],
                   prompt_version=VERSION, attempt=number, compiler_or_verifier_error=error,
                   final_status=status, final_output_or_not_representable=output,
                   claim_check_result=check_claims(lead["claims"], observed),
                   cost_usd=0, dataset="invented-fixture", rank=None)
        if status != "RETRY":
            break


def complete_replay(observed, output):
    # SUCCESS is specific to the one pinned FLEET-513 plan and its first decision.
    packet = emit.validate(output)["packet"]
    fixed = dict(asset=packet["symbol"], timeframe=packet["cadence"],
                 lookback_bars=packet["feature"]["lookback_bars"],
                 config_sha256="fe21189fff5651c26bcf3e87c3a6b173f53bfdfe3309cbead0f1f2b7fb5f2147",
                 plan_sha256=PLAN_PIN, tape_sha256=batch.FIXTURE_PIN,
                 decision_at="2026-01-02T01:00:00Z", bars=2)
    units = {"gross_units", "starting_units", "loss_units", "peak_units"}
    if observed.keys() != fixed.keys() | units | {"regime_sign", "direction", "close_return"}:
        return False
    if any(type(observed[k]) is not type(v) or observed[k] != v for k, v in fixed.items()):
        return False
    change = observed["close_return"]
    return (type(change) is float and math.isfinite(change)
            and type(observed["regime_sign"]) is int
            and observed["regime_sign"] == (change > 0) - (change < 0)
            and type(observed["direction"]) is int and abs(observed["direction"]) <= 1
            and all(type(observed[k]) is int and observed[k] >= 0 for k in units)
            and observed["starting_units"] > 0 and observed["peak_units"] > 0)


def public_refusal(row):
    # Accept only source-level decisions. No packet, observed market claim or replay.
    for key in ("source_id", "title", "source_url", "pinpoint", "version_date"):
        if not isinstance(row[key], str) or not row[key].strip() or len(row[key]) > 4096:
            return False
    digest = row["pdf_sha256"]
    if row["prompt_version"] == "public-doi-v1":
        # A DOI identifies a work. The pinpoint must identify the edition read.
        if not (re.fullmatch(r"doi:10[.][0-9]{4,9}/[a-z0-9]+(?:[.-][a-z0-9]+)*", row["source_id"])
                and row["source_url"] == "https://doi.org/" + row["source_id"][4:]
                and row["subject"] == "journal-article"):
            return False
        if digest is None and row["source_form"] != "public-text":
            return False
        if digest is not None and row["source_form"] != "pdf":
            return False
    elif not (re.fullmatch(r"arXiv:[0-9]{4}[.][0-9]{5}v[1-9][0-9]*", row["source_id"])
              and row["source_url"] == "https://arxiv.org/abs/" + row["source_id"][6:]
              and row["subject"] in ("q-fin.TR", "q-fin.ST", "q-fin.PM", "q-fin.PR", "q-fin.CP")
              and digest is not None):
        return False
    if digest is not None and not (isinstance(digest, str) and re.fullmatch("[0-9a-f]{64}", digest)):
        return False
    gaps = row["missing_primitives"]
    check = row["claim_check_result"]
    expected = check.get("expected") if isinstance(check, dict) else None
    return (row["dataset"] == "public-paper-paraphrase" and row["attempt"] == 1
            and row["final_status"] == REFUSAL and row["score"] is None
            and row["replay"] == "NOT_PROVED" and row["training_eligibility"] == "UNVERIFIED"
            and date.fromisoformat(row["version_date"]).isoformat() == row["version_date"]
            and isinstance(gaps, list) and gaps
            and all(isinstance(g, str) and re.fullmatch("[a-z][a-z_]*", g) for g in gaps)
            and len(set(gaps)) == len(gaps)
            and isinstance(expected, dict) and expected.keys() == {"asset", "timeframe"}
            and valid_paper(dict(row, claims=expected)) and check == check_claims(expected, {}))


def trace_line(row):
    keys = {"source_id", "paper_excerpt", "prompt_version", "attempt", "compiler_or_verifier_error",
            "final_status", "final_output_or_not_representable", "claim_check_result",
            "cost_usd", "dataset", "rank"}
    public = isinstance(row, dict) and row.get("prompt_version") in ("public-sweep-v1", "public-doi-v1")
    if public:
        if row["prompt_version"] == "public-doi-v1":
            keys.add("source_form")
        keys.update({"title", "source_url", "version_date", "subject", "pinpoint", "pdf_sha256",
                     "missing_primitives", "score", "replay", "training_eligibility"})
    if not isinstance(row, dict) or row.keys() != keys:
        raise ValueError("invalid trace fields")
    status, output = row["final_status"], row["final_output_or_not_representable"]
    error, check = row["compiler_or_verifier_error"], row["claim_check_result"]
    if public:
        if not public_refusal(row):
            raise ValueError("invalid public refusal")
    elif row["prompt_version"] != VERSION or row["dataset"] != "invented-fixture":
        raise ValueError("invalid fixture source")
    if (type(row["attempt"]) is not int
            or not 1 <= row["attempt"] <= MAX_ATTEMPTS
            or type(row["cost_usd"]) is not int or row["cost_usd"] != 0 or row["rank"] is not None
            or not all(isinstance(row[k], str) and row[k].strip() for k in ("source_id", "paper_excerpt"))
            or not isinstance(check, dict) or not isinstance(check.get("expected"), dict)
            or not isinstance(check.get("observed"), dict)
            or (status != "SUCCESS" and check.get("result") == "MATCH")
            or (status == "SUCCESS" and (error is not None or not complete_replay(check["observed"], output)))
            or check != check_claims(check["expected"], check["observed"])
            or status not in ("SUCCESS", "FAILED", "RETRY", REFUSAL)
            or (status == REFUSAL and (output != REFUSAL or error is not None))
            or (status == "RETRY" and error not in REPAIRABLE)
            or (status in ("RETRY", "FAILED") and error not in ERRORS)):
        raise ValueError("invalid trace")
    if status not in ("SUCCESS", REFUSAL) and output is not None:
        raise ValueError("unexpected output")
    return encode(row) + b"\n"


def papers(stream):
    while raw := stream.readline(batch.LIMIT + 1):
        if len(raw) > batch.LIMIT:
            while raw and not raw.endswith(b"\n"):
                raw = stream.readline(batch.LIMIT + 1)
            yield None
            continue
        try:
            yield batch.decode(raw)
        except batch.BAD_INPUT:
            yield None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--attempts", type=int, choices=range(1, MAX_ATTEMPTS + 1), default=2)
    args = parser.parse_args()
    with (FIXTURE / "claims.jsonl").open("rb") as corpus, tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        batch.build(directory)
        for lead in papers(corpus):
            for row in attempts(lead, FixtureExtractor(), directory, args.attempts):
                sys.stdout.buffer.write(trace_line(row))


if __name__ == "__main__":
    main()
