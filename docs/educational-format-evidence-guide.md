# Educational guide: format acceptance is not evidence of truth

**Scope:** Static human-facing exercise. All municipalities, sources, records, dates and values are invented. This guide describes a paper-only illustrative format, not an actual application, parser, database, provider or Gelt behavior. No financial data, execution or live activity is authorized.

## Two separate questions

A record may follow the requested written format without having evidence for the claim it contains. Conversely, a record with a formatting discrepancy can have an identifiable supporting source. Keep the format result separate from the evidence result; do not describe an untested or unsupported claim as verified.

For this guide only, fictional Marzipan Cove uses the following paper format: exactly five fields in order, separated by a vertical bar.

`record ID | source reference | declared measure | observation date | count`

- Record ID is the letter R plus two digits; source reference is the letter S plus two digits.
- The declared measure is either `visits` (entrances) or `people` (distinct people).
- The date uses YYYY-MM-DD with a valid calendar date; count uses decimal digits representing a nonnegative whole number.
- A format PASS establishes only compliance with these conventions. Whether a source reference exists and supports the stated measure, date and count is a separate comparison.

For the evidence column, SUPPORTED means the supplied fictional source explicitly supports that claim; UNRESOLVED means required supporting evidence is missing or unavailable; CONTRADICTED means the supplied source expressly contradicts it; NOT_EVALUATED means no evidence comparison was performed. These are local teaching categories, not application statuses.

## Six independent cases

### F01 — Valid shape, no supporting source supplied

- Input F01-R: `R01 | S01 | visits | 2026-02-04 | 36`
- Evidence E01: The exercise supplies no source S01 or other record-level evidence for 36 entrances.

**Format:** PASS. **Claim evidence:** UNRESOLVED.

**Supported interpretation:** The five fields are structurally acceptable. The count and source claim are not established by that format.

**Limit:** Do not call 36 an observed fact merely because a row can be read. The absence of supporting evidence does not prove the claim false.

### F02 — Same claim, a different presentation

- Input F02-R: `R02; S02; visits; 2026-03-06; 19`
- Fictional source E02 (S02 v1): explicitly identifies R02, March 6, 2026 and 19 recorded entrance visits.
- Evidence E02 also states the five semicolon-separated values are the same five fields in the same order as the paper format.

**Format:** FAIL against the vertical-bar convention. **Claim evidence:** SUPPORTED by E02.

**Supported interpretation:** The display does not follow the required separator rule, although its meaning is documented and matches the supplied source. This is a representation difference, not a contradiction in the count.

**Limit:** A different format is not evidence of inaccuracy. No claim is made about whether a software parser accepts either form.

### F03 — Structurally valid source reference, but no matching evidence

- Input F03-R: `R03 | S99 | people | 2026-04-18 | 8`
- Evidence E03: The fictional source index lists S03 and S04 only; it contains no S99 entry. Neither listed source establishes this claim.

**Format:** PASS. **Claim evidence:** UNRESOLVED.

**Supported interpretation:** S99 matches the reference pattern, but the supplied index does not resolve that reference. The row does not establish eight distinct people.

**Limit:** An absent reference in the supplied index does not show that the claimed count is false or that such a source could never exist.

### F04 — Date-format discrepancy with explicit source evidence

- Input F04-R: `R04 | S04 | visits | 21-May-2026 | 12`
- Fictional source E04 (S04 v1): R04 observation occurred on 2026-05-21 and records 12 entrances. E04 explicitly identifies the textual date in F04-R as that date.

**Format:** FAIL because 21-May-2026 is not YYYY-MM-DD. **Claim evidence:** SUPPORTED by E04.

**Supported interpretation:** The stated source links the textual date and value to one observation. The required paper representation would use 2026-05-21, without altering the supported meaning.

**Limit:** Do not infer date interpretations when such a link is missing, or claim that a format correction remeasures the observation.

### F05 — Accepted shape, semantic contradiction

- Input F05-R: `R05 | S05 | people | 2026-06-09 | 24`
- Fictional source E05 (S05 v1): R05 on 2026-06-09 records 24 entrance events, including possible repeat visits; explicitly states that no distinct-person count was recorded.

**Format:** PASS. **Claim evidence:** CONTRADICTED as a description of what S05 recorded.

**Supported interpretation:** The label 'people' is allowed syntactically but is inconsistent with the supplied source's recorded measure. The source supports 24 visits, not a recorded count of 24 distinct people.

**Limit:** The actual number of distinct people remains unknown; this does not establish that exactly 24 distinct persons could not have visited.

### F06 — A reported format result has a bounded scope

- Inputs F06-A and F06-B: `R06 | S06 | visits | 2026-07-02 | 0` and `R07 | S06 | visits | 2026-07-03 | 5`.
- Evidence E06: A fictional paper review note records FORMAT PASS for these two rows and explicitly states that the source, count accuracy, coverage and any claim beyond field shape were not reviewed.

**Format:** PASS. **Claim evidence:** NOT_EVALUATED.

**Supported interpretation:** The reported result concerns the two rows' written shape. Neither zero nor five has been independently substantiated by this review note.

**Limit:** A limited format pass is not an authenticity, completeness, coverage, measurement accuracy or reader-understanding pass.

## Fixed static review checks

The criteria below evaluate the written fictional evidence and manual paper conventions, not actual parsing or software.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | F01 / E01 | Five valid fields; no supplied source evidence; format PASS distinct from UNRESOLVED claim. |
| C02 | F02 / E02 | Semicolon separator violates declared convention; separately supplied record supports date, measure, count. |
| C03 | F03 / E03 | S99 matches reference shape but is absent from supplied index; do not infer factual falsity. |
| C04 | F04 / E04 | Nonconforming date presentation; explicit source link establishes stated meaning, not a second measurement. |
| C05 | F05 / E05 | Valid allowed label but source contradicts the claim that it recorded distinct people; preserve unknown actual people count. |
| C06 | F06 / E06 | Two shape-only passes, evidence comparison NOT_EVALUATED, no broader review outcome inferred. |
| C07 | All six | Exact input/evidence identifiers, two distinct outcomes, a supported interpretation and explicit limitation; no cross-case inference. |
| C08 | Entire guide | All fictional, no real parser or operational behavior, no human-comprehension or accessibility claim. |

**Review limits:** Human comprehension, mobile rendering and assistive-technology compatibility are NOT_EVALUATED.
