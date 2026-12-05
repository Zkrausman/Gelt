# Educational guide: tracing a fictional source record to a derived display

**Scope:** Static human-facing material. Every municipality, source, record, transformation note, date and value below is invented. No actual municipal observations, financial data, provider behavior or Gelt behavior are represented. This is a paper-only explanation, not a transformation workflow, implementation or authorization to execute.

## What a lineage note can and cannot establish

A lineage note identifies which source record or records a derived presentation uses, the source version, and the documented selection or presentation change. Keep the original records distinct from derived displays. A note may establish a specific connection and its scope without verifying the accuracy of the source or any undocumented intermediate step.

A transformation is not necessarily a correction: selecting a subset, mapping a label or changing presentation need not replace any source record. A source name by itself does not establish that a particular record or transformation was used. If a link is unavailable, retain the uncertainty rather than reconstructing an undocumented path.

## Six independent fictional cases

The municipality of Copperlily and all sources below are fictional. Each case is separate and does not contribute to a cross-case dataset. ID labels identify records within this guide only; source versions are stated with each example.

### L01 — A named selection with retained source records

- Source SRC01, Neighborhood Help Desk Register (NHD) v1, 2026-02-07: SRC01-A morning, 14 requests; SRC01-B afternoon, 17 requests; SRC01-C evening, 5 requests.
- Derived display DER01 (Morning Desk Card v1): morning, 14 requests.
- Lineage note N01: DER01 uses SRC01-A only, from NHD v1, with no value change. SRC01-B and SRC01-C remain in the original register.

**Supported reading:** DER01 is a view of the named morning record. Its count is traceable to SRC01-A, not a new measurement.

**Limit:** DER01 does not describe other sessions, and the selection does not imply that the excluded source rows were invalid.

### L02 — A documented label mapping

- Source SRC02-A, Workshop Room Register (WRR) v1, 2026-03-11: code RM-A; 23 visits.
- Derived display DER02 (Workshop Room Card v1): Studio Room; 23 visits.
- Lineage note N02: The fictional WRR v1 label key maps RM-A to Studio Room. DER02 uses SRC02-A and replaces the displayed code with its declared text label; the visit measure and value are unchanged.

**Supported reading:** The text label is traceable to the supplied version-specific mapping. The 23 visits come from the original record.

**Limit:** The mapping establishes no identity beyond this declared source key. No inference about any other code, source version or physical room follows.

### L03 — Grouped presentation without new quantity claims

- Source SRC03, Community Notice Ledger (CNL) v1, 2026-04-19: SRC03-A courtyard, open; SRC03-B hall, closed; SRC03-C reading corner, open.
- Derived display DER03 (Daily Room Board v1): Open heading — courtyard (SRC03-A), reading corner (SRC03-C); Closed heading — hall (SRC03-B).
- Lineage note N03: DER03 uses all three CNL v1 records and places each beneath its recorded status heading; no recorded status is modified.

**Supported reading:** The board preserves each individual status and source link while presenting the records in groups.

**Limit:** Group headings do not establish duration, capacity, total attendance or status at times outside the recorded observations.

### L04 — Documented exclusion is not deletion or correction

- Source SRC04, Event Display Register (EDR) v1, 2026-05-09: SRC04-A confirmed event, 12 seats; SRC04-B tentative event, 18 seats.
- Derived display DER04 (Confirmed Event List v1): SRC04-A, 12 seats.
- Lineage note N04: The display is expressly limited to events labeled confirmed in EDR v1. SRC04-B is excluded from DER04 because it is tentative; it remains in the source unchanged.

**Supported reading:** The original records and exclusion reason explain why one item appears on DER04. The presentation does not withdraw or revise the tentative record.

**Limit:** Do not infer that the tentative event was canceled, that its seat count was wrong, or that 12 is a total of seats for all events.

### L05 — A two-step documented lineage chain

- Source SRC05-A, Courtyard Information Sheet (CIS) v1, 2026-06-13: code C-2; water-station status available.
- Intermediate INT05 (Status Label Card v1): East Courtyard; water-station status available.
- Final display DER05 (Daily Information Summary v1): East Courtyard — available.
- Lineage note N05-1: CIS v1's supplied name key maps C-2 to East Courtyard. INT05 uses SRC05-A, expanding only the code.
- Lineage note N05-2: DER05 uses INT05, placing the location and the unchanged status in one line.

**Supported reading:** The documented chain is SRC05-A → INT05 → DER05. Both presentation steps and the retained status are traceable to the stated records.

**Limit:** This does not verify the actual water station or its later status. Neither note supports an undocumented further transformation.

### L06 — A displayed number whose transformation is unknown

- Source SRC06-A, Service Counter Daily Note (SCD) v1, 2026-07-22: 30 recorded requests.
- Derived display DER06 (Service Overview v1): 27 requests for that date, with the source name SCD printed beside it.
- Lineage evidence N06: The overview does not identify a source record ID, source version, selection rule, intermediate record or correction note for DER06. The supplied SRC06-A is the only SCD record in this exercise.

**Supported reading:** The overview attributes its figure to a named source, but the link to SRC06-A or another specific record and the reason for the different displayed number are UNKNOWN. Keep both stated values visible as separate evidence.

**Limit:** Do not assert that three requests were excluded, that 27 is a corrected count, or that either number verifies the other. The transformation path is unresolved.

## Fixed static review checks

These criteria evaluate the written fictional source links and explicitly stated presentation notes, not software or actual source records.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | L01 / N01 | Trace DER01 to SRC01-A and version; other records preserved, no implied invalidity. |
| C02 | L02 / N02 | Identify the version-specific RM-A → Studio Room mapping and unchanged visits count of 23. |
| C03 | L03 / N03 | All three explicit source links retained under matching status headings; no new quantity or time claim. |
| C04 | L04 / N04 | Confirmed-only inclusion documented; tentative source retained, no assumed cancellation or correction. |
| C05 | L05 / N05-1, N05-2 | Both source-to-intermediate and intermediate-to-display links explicit; unchanged status traceable, no unsupported physical claim. |
| C06 | L06 / N06 | Source name alone does not establish record-level lineage; specific link and transformation UNKNOWN, no invented exclusion or correction. |
| C07 | All six | Source/version where supplied, exact source and derived identifiers, documented transformation or explicitly unknown link, supported reading and limitation. |
| C08 | Entire guide | Fictional scope explicit; not implementation, workflow or operational behavior; no human-comprehension or accessibility claim. |

**Review limits:** Human comprehension, mobile rendering and assistive-technology compatibility are NOT_EVALUATED.
