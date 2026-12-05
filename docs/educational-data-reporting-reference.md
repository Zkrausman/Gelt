# Educational reference: labeling data observations

**Reference version:** 1.0 (2026-12-01)  
**Scope:** Static educational examples only. Every source, record, value and version below is invented for this document. No actual library, dataset, provider, or Gelt behavior is represented. This reference does not alter the existing documentation unknowns about measurement units, observation periods, range boundaries, missing-observation labels or fallback-observation labels. It does not authorize execution or live activity.

## Reading the labels

In these fictional examples, a **visit** means one recorded entrance to an imaginary city-library branch, not a unique person. Hours open means the total time, in hours, that the fictional reading room was open during the observation period. The reporting month is the calendar month covered by the observation, not the month of the source release. Observation-period start dates are inclusive and end dates are exclusive. Dates shown are local calendar dates in the fictional example, not inferred time-zone settings. The source name identifies the invented record collection; the version identifies a frozen release of that collection. A release date is separate from the observation period.

Observation labels are example-specific:

- **Observed:** an example record contains a value, including a genuine zero.
- **Missing:** an expected example record contains no value; display an em dash rather than zero.
- **Not applicable:** the measure does not apply to this example branch and period.
- **Estimated:** a made-up illustrative value not labeled as observed; its origin is explicitly identified.
- **Revised:** an illustrative replacement issued in a later fictional version, not an additional observation.

These terms are teaching conventions for this reference, not definitions of Gelt labels or actual provider behavior.

## Fixed review examples

All examples use invented sources: **Fictional City Library Monthly Register** (FCLMR), **Fictional City Library Planning Note** (FCLPN), and **Fictional Room Survey**. None exists outside this reference.

| ID | Fictional subject | Source / version (release date) | Unit | Observation period [start, end) | Display | Label / interpretation |
| --- | --- | --- | --- | --- | --- | --- |
| E01 | Cedar branch | FCLMR v1 (2026-03-05) | visits | 2026-02-01 to 2026-03-01 | 124 | Observed; 124 entrances in February. |
| E02 | Maple branch | FCLMR v1 (2026-03-05) | visits | 2026-02-01 to 2026-03-01 | 0 | Observed; recorded count is zero, not missing. |
| E03 | Birch branch | FCLMR v1 (2026-03-05) | visits | 2026-02-01 to 2026-03-01 | — | Missing; no February value recorded in this example. |
| E04 | Unopened Pine branch | FCLMR v1 (2026-03-05) | visits | 2026-02-01 to 2026-03-01 | — | Not applicable; no measurement applies to this fictional unopened branch. |
| E05 | Birch branch | FCLPN v1 (2026-03-06) | visits | 2026-02-01 to 2026-03-01 | 90 | Estimated; invented planning-note value, not an observed count and not a substitute for E03. |
| E06 | Cedar branch | FCLMR v2 (2026-03-12) | visits | 2026-02-01 to 2026-03-01 | 126 | Revised; later version replaces E01 for the same subject and period; do not add the two. |
| E07 | Cedar branch | FCLMR v3 (2026-04-05) | visits | 2026-03-01 to 2026-04-01 | 138 | Observed; a different month from E01/E06. |
| E08 | Cedar branch reading room | Fictional Room Survey v1 (2026-03-05) | hours open | 2026-02-01 to 2026-03-01 | 160 | Observed; different unit from visits; not directly comparable or additive. |
| E09 | Maple branch | FCLMR v3 (2026-04-05) | visits | 2026-03-01 to 2026-04-01 | — | Missing; distinct from the observed zero in E02. |

## Independent review checklist

A reviewer can check the following predetermined expectations directly against the table. These are static document-review criteria, not test cases for software.

| Check | Examples | Expected evidence |
| --- | --- | --- |
| C01 | E01 | Source, version, release date, unit, start/end dates, value and label are present. |
| C02 | E02 | Observed zero is explicitly distinguished from a missing record. |
| C03 | E03 | Missing value uses an em dash and is not represented as zero. |
| C04 | E04 | Not applicable is distinguished from missing despite the same display glyph. |
| C05 | E05 | Estimated value has a separately named source and is not treated as observed or a replacement for the missing record. |
| C06 | E01, E06 | Versions and release dates differ while the observation period is unchanged; revised value is not additive. |
| C07 | E06, E07 | February ends at the March start; periods use the stated inclusive/exclusive convention. |
| C08 | E01, E08 | Visits and hours open remain visibly different units. |
| C09 | E02, E09 | Zero and missing remain distinct across months for the same fictional branch. |

Reviewers should also confirm that all data and sources are fictional, the five existing documentation unknowns remain unresolved, and no implementation or live activity is implied.
