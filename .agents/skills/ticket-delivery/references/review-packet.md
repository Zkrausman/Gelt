# Blind review packet

The parent records the base and candidate SHAs, manifest, check receipts
and mergeability separately. Include new files in the frozen commit.
Give the fresh reviewer only the governing spec and complete actual patch
(`git diff --no-ext-diff --no-renames BASE HEAD`). Exclude builder narrative,
identity, suggested verdicts and prior review commentary.

Apply the model selection in ../SKILL.md once. Read only the supplied inputs.
Check acceptance, regression tests, scope and applicable safety invariants.
Use zero flattery. Return PASS or REAL BUG: <concrete repro> with the path,
trigger and violated requirement. If proof is missing, STATUS: BLOCKED with
the exact gap is a successful identification of uncertainty and blocks delivery.
