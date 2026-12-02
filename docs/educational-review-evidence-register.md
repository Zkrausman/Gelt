# Proposed educational documentation review-evidence register

- **Snapshot observed:** December 1, 2026, 23:38 US Eastern time (UTC−05:00).
- **Disposition:** Proposed documentation register, not an adoption decision.
- **Scope:** Actual review metadata for eight offline educational Markdown proposals; the guides themselves use fictional nonfinancial examples. Nothing here establishes actual municipal data, financial information, Gelt behavior, operating authority or implementation acceptance. No execution or live activity is authorized.

## How to read the evidence

This register responds to the evidence-backed review and adoption objectives in [draft roadmap PR #98](https://github.com/Zkrausman/Gelt/pull/98), exact roadmap head `8257eadf2472d368ab6927022a6ded043a2e907f`. That roadmap is a proposal, not an adopted commitment.

The evidence below separates four questions:

- **Independent static review:** A separately supplied exact-commit review receipt supports its stated document-only review scope. Where a receipt reports a manager static result, that result is attributed separately.
- **Hosted CI:** GitHub's recorded Gelt Continuous Integration outcome associated with the exact proposal head; only the listed run is reported.
- **Formal GitHub review:** Submitted GitHub reviews and review threads are reported separately from independent local static evidence; applicable repository review and approval requirements are not inferred.
- **Human adoption or acceptance:** A separate human decision about the educational artifact, if supplied. Static PASS, hosted CI PASS, ready-for-review state and mergeability do not establish formal GitHub approval or a human adoption decision.

Each row identifies the proposal by its full head SHA and changed document path. The common observed target base is `4d32cfe9daa9ba8b74698aa365161d97bc27e873` on the master branch.

## Exact proposal and verification evidence

| Proposal / document path | Exact head | Independent static receipt | Hosted Gelt CI |
|---|---|---|---|
| [#102](https://github.com/Zkrausman/Gelt/pull/102) `docs/educational-data-reporting-reference.md` | `835ce02d3eb900381954ec852cd204e7bd6c2174` | E102 — PASS for exact changed paragraph; nine cases unchanged; manager static result 9/9 | [46797411113](https://github.com/Zkrausman/Gelt/actions/runs/46797411113) — success |
| [#103](https://github.com/Zkrausman/Gelt/pull/103) `docs/educational-linear-data-reading-guide.md` | `419714e7289c86b85a452099c6b4d21520c51d1e` | E103 — PASS; 3/3 reused cases, 5/5 fixed criteria | [46794332345](https://github.com/Zkrausman/Gelt/actions/runs/46794332345) — success |
| [#104](https://github.com/Zkrausman/Gelt/pull/104) `docs/educational-source-correction-guide.md` | `f7510012a0e7facdabdd6dfc52f5826574840b7b` | E104 — PASS; 6/6 cases, 8/8 fixed criteria | [46801205984](https://github.com/Zkrausman/Gelt/actions/runs/46801205984) — success |
| [#105](https://github.com/Zkrausman/Gelt/pull/105) `docs/educational-count-aggregation-guide.md` | `a6019ac935b3229f9d26f10c90d6562c75db2adf` | E105 — PASS; 6/6 cases, 8/8 fixed criteria | [46803388514](https://github.com/Zkrausman/Gelt/actions/runs/46803388514) — success |
| [#106](https://github.com/Zkrausman/Gelt/pull/106) `docs/educational-observation-coverage-guide.md` | `e4a36dc98d99c66a1c6b4a19ecea76f716ced6b6` | E106 — PASS; 6/6 cases, 8/8 fixed criteria | [46804094307](https://github.com/Zkrausman/Gelt/actions/runs/46804094307) — success |
| [#107](https://github.com/Zkrausman/Gelt/pull/107) `docs/educational-timestamp-spacing-guide.md` | `5002b7d7032d3e6cc437e7a0cc78ba459c4c6501` | E107 — PASS; 6/6 cases, 8/8 fixed criteria | [46806038993](https://github.com/Zkrausman/Gelt/actions/runs/46806038993) — success |
| [#108](https://github.com/Zkrausman/Gelt/pull/108) `docs/educational-rate-denominator-guide.md` | `ff8ce4a7d4fddacfddc6e86bd86acb03803232b3` | E108 — PASS; 6/6 cases, 8/8 fixed criteria | [46808529688](https://github.com/Zkrausman/Gelt/actions/runs/46808529688) — success |
| [#109](https://github.com/Zkrausman/Gelt/pull/109) `docs/educational-rounding-precision-guide.md` | `026397a448688baedf589cc3cce1ec0b3ae47361` | E109 — PASS; 6/6 cases, 8/8 fixed criteria | [46808576406](https://github.com/Zkrausman/Gelt/actions/runs/46808576406) — success |

The E102–E109 labels below refer to coordinator-supplied independent local static review receipts consulted at preparation time. They are summarized to make the scope traceable; the original local artifacts are not public links or bundled with this register.

| Evidence ID | Local receipt filename | Scope and caveat |
|---|---|---|
| E102 | `gelt-102.md` | Follow-up terminology correction; nine unchanged examples; independent reviewer verified the exact changed paragraph. The 9/9 fixed-criteria result is the manager static result reported in the receipt, not a separately reproduced nine-check independent result. No human evaluation. |
| E103 | `gelt-103.md` | Three reused fictional records preserved; exact-head static checklist; receipt noted a stale-description issue. Its resolution is not established by this receipt or the retained snapshot. |
| E104 | `gelt-source-correction.md` | Six explicit correction, withdrawal, conflict and scope cases; no real observations. |
| E105 | `gelt-count-aggregation.md` | Compatible scope arithmetic, duplicate/overlap and missing-value limits. |
| E106 | `gelt-observation-coverage.md` | Complete, partial, sampled and unknown coverage; optional nonblocking heading wording suggestion noted. |
| E107 | `gelt-timestamp-spacing.md` | Scheduled gaps, event intervals, equal timestamps, order, missing versus absent rows. |
| E108 | `gelt-statistical-package.md` | Rate/denominator arithmetic and scope; exact head unchanged at review. |
| E109 | `gelt-statistical-package.md` | Rounding interval, retained versus displayed totals, quotient, tie rules, units and cross-guide consistency. |

No receipt is a formal GitHub approval or a substitute for repository-required gates. The independent static receipts are evidence only for their named commits and checks. They do not establish broader correctness or actual reader understanding.

## Formal GitHub review and separate human acceptance

Authorized read-only GitHub metadata at the snapshot showed all eight proposals open, non-draft, unmerged and mergeable, with no formal review submissions and no review threads returned. Each changed exactly one Markdown file. No branch protection or required approval policy is inferred from mergeability. No formal GitHub review was returned in this snapshot; a separate human acceptance decision is not established. Neither observation determines who may review or approve under applicable repository rules.

| Proposal | Formal reviews returned | Review threads returned | State at snapshot | Human acceptance decision / evidence |
|---|---:|---:|---|---|
| #102 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #103 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #104 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #105 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #106 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #107 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #108 | 0 | 0 | Open, ready for review, unmerged | __________________ |
| #109 | 0 | 0 | Open, ready for review, unmerged | __________________ |

**Human acceptance remains UNKNOWN for every row.** Human comprehension, mobile rendering and assistive-technology compatibility remain NOT_EVALUATED. A blank field does not count as a pass.

For a future human decision, record the exact artifact and revision, reviewer, date, decision, named evidence and remaining caveats. Do not retrospectively label this snapshot as adoption. If the head, base, evidence or review state changes, distinguish this dated snapshot from the later observation and re-evaluate the relevant gates before recording a new decision.

- Reviewer: ____________________
- Decision date and local time: ____________________
- Exact revision reviewed: ____________________
- Decision and supporting evidence: ____________________
- Outstanding conditions or unresolved questions: ____________________

## Static register acceptance checks

| Check | Acceptance criterion |
|---|---|
| C01 | Eight rows #102–#109 with unique full exact heads and corresponding changed document paths. |
| C02 | Each independent receipt refers to the exact head and its actual scope; manager-reported static counts are separately attributed, and local-only evidence limitations and unresolved metadata notes are retained. |
| C03 | Each CI link names the recorded successful run associated with that exact head; no unobserved workflow or test result invented. |
| C04 | All eight formal-review counts, thread counts and readiness/unmerged states match the observed metadata. |
| C05 | Formal GitHub review and separate human adoption are distinguished; formal approval is not established, human decision fields are blank, accessibility/comprehension not evaluated. |
| C06 | Dated snapshot, roadmap proposal status and scope explicit; no operational authority, actual records or unsupported runtime claims. |
