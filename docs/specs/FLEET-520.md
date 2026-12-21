---
ticket: FLEET-520
scope: public arXiv crypto rule distillation and primitive inventory
profile: crypto-rules/v1
---

# Public paper sweep

## Changed files

- `research/intake/public-sweep.jsonl` records one reviewed decision per versioned
  source. Each excerpt is a paraphrase. PDF SHA-256 covers the downloaded bytes.
- `research/intake/harness.py` validates public refusals separately from fixtures.
  `research/intake/test_harness.py` checks round trips and rejects fabricated evidence.
- [Gap report](../research/paper-sweep-gap-report.md) maps trace line numbers to
  citations and distinguishes shared blockers from sufficient changes.
- `docs/specs/FLEET-520.md` records scope and offline checks.

## Evidence

The six source lanes produced 17 distinct studies. Review found no complete
translation. No packets were emitted or passed to a compiler. The public
records extend the refusal path only. They supply no trading, data acquisition,
redistribution, training or spending authority.

The [intake commands](../../research/intake/README.md) ran separately. The
three fixture candidates were unranked and NOT_PROVED, including one
two-bar invented replay. The harness emitted five invented attempts for
four examples. Five batch tests and five harness tests passed.

Run this check from the checkout root to reproduce the refusal checks and
inventory without downloads, model calls or executing source material.

```sh
python3 -I -S -B - <<'PY'
from collections import Counter
from datetime import date
import json, re, sys
sys.path.insert(0, "research/intake")
import harness

seen, counts, core = set(), Counter(), Counter()
with open("research/intake/public-sweep.jsonl") as stream:
    for number, line in enumerate(stream, 1):
        row = json.loads(line)
        assert harness.trace_line(row) == line.encode()
        paper = row["source_id"].removeprefix("arXiv:")
        assert re.fullmatch(r"[0-9]{4}\.[0-9]{5}v[1-9][0-9]*", paper)
        assert row["source_url"] == "https://arxiv.org/abs/" + paper
        assert date.fromisoformat(row["version_date"])
        assert re.fullmatch("[0-9a-f]{64}", row["pdf_sha256"])
        seen.add(paper.split("v")[0])
        gaps = row["missing_primitives"]
        assert len(gaps) == len(set(gaps)) > 1
        counts.update(gaps)
        if row["subject"] in {"q-fin.TR", "q-fin.PM", "q-fin.ST"}:
            core.update(gaps)
        assert row["dataset"] == "public-paper-paraphrase"
        assert row["prompt_version"] == "public-sweep-v1"
        assert row["final_status"] == row["final_output_or_not_representable"] == harness.REFUSAL
        assert row["compiler_or_verifier_error"] is row["score"] is row["rank"] is None
        assert type(row["cost_usd"]) is int and row["cost_usd"] == 0
        assert row["attempt"] == 1 and row["replay"] == "NOT_PROVED"
        check = row["claim_check_result"]
        assert harness.valid_paper(dict(row, claims=check["expected"]))
        assert check == harness.check_claims(check["expected"], {})
        assert check["result"] == "UNVERIFIABLE"
    assert len(seen) == number == 17
assert dict(counts.most_common(4)) == dict(daily_clock=9, signed_position=8,
                                          joint_weights=8, ma_pair=5)
assert [core[k] for k, _ in counts.most_common(4)] == [8, 7, 7, 4]
PY
```
