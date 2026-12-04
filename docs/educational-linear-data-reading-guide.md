# Reading fictional dataset records in a linear format

**Scope:** Static, text-only educational reference. The following examples are adapted from [draft PR #102, Educational reference: labeling data observations](https://github.com/Zkrausman/Gelt/pull/102) at [its referenced version](https://github.com/Zkrausman/Gelt/blob/75d9bf2a13d75a8a8c0cdfbf345abecc2cb801ea/docs/educational-data-reporting-reference.md). All sources, records and values are expressly fictional; none represents real data or Gelt behavior. No execution or live activity is authorized.

## Reading order

Read each record from top to bottom. The field labels are repeated so that each block can be understood without referring to a previous block, a table heading or a color legend. In these examples, the observation-period start is inclusive and the end is exclusive. The reporting month is the calendar month covered by the observation, not the month of the source release.

### Example E02 — recorded zero

- Subject: Maple branch.
- Fictional source: Fictional City Library Monthly Register.
- Source version: v1; released 2026-03-05.
- Unit: visits (recorded entrances, not unique people).
- Reporting month: February 2026.
- Observation period: 2026-02-01 to 2026-03-01.
- Displayed value: 0.
- Observation label: Observed.
- Meaning: The fictional record contains zero visits, not a missing value.

### Example E03 — missing observation

- Subject: Birch branch.
- Fictional source: Fictional City Library Monthly Register.
- Source version: v1; released 2026-03-05.
- Unit: visits (recorded entrances, not unique people).
- Reporting month: February 2026.
- Observation period: 2026-02-01 to 2026-03-01.
- Displayed value: — (no value).
- Observation label: Missing.
- Meaning: No value was recorded for this fictional record; the dash does not mean zero.

### Example E06 — revised observation

- Subject: Cedar branch.
- Fictional source: Fictional City Library Monthly Register.
- Source version: v2; released 2026-03-12.
- Unit: visits (recorded entrances, not unique people).
- Reporting month: February 2026.
- Observation period: 2026-02-01 to 2026-03-01.
- Displayed value: 126.
- Observation label: Revised.
- Meaning: This later fictional version replaces E01 (124 visits, v1, same period) rather than adding another observation.

## Fixed reader checklist

The following five questions can be checked directly against the text:

1. Does every block repeat the subject, full source name, source version and release date?
2. Does every block state the unit, reporting month and observation period, and does the guide explicitly describe the boundary convention?
3. Can a reader distinguish observed zero from a missing observation without interpreting the dash alone?
4. Does the revised example identify the replaced record and distinguish its version from the original?
5. Can the three blocks be read in a linear order without a table, color or an image?

## Review limits

This is a Markdown presentation example, not a tested phone interface or an accessibility-conformance claim. Actual mobile rendering, assistive-technology compatibility and human readability have not been measured. The five existing Gelt documentation unknowns remain unresolved. The draft source is referenced only and is not modified.
