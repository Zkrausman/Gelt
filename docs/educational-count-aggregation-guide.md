# Educational guide: when fictional service counts can be combined

**Scope:** Static, human-facing teaching material only. Every municipality, service, source, record, period and value below is invented. Nothing represents actual municipal data, financial data, provider behavior or Gelt behavior. This guide does not authorize execution or live activity.

## Before adding counts

A total has meaning only when the quantities represent a compatible measure and unit, cover an explicitly defined scope, and count each intended event or entity at most once. Matching unit labels alone are not sufficient. Check whether records duplicate each other, refer to overlapping groups, describe different measures, or lack observations needed for the intended total.

For a total of distinct people, even non-overlapping calendar periods are not necessarily disjoint populations: the same person may appear in both. An event count and a distinct-person count make different claims.

The fictional municipality below is Sunwillow. Each example is independent, not part of a single combined dataset. Source labels and record IDs refer only to the invented records printed here. Observation dates are local calendar dates; the examples do not infer time-zone settings.

## Six fictional cases

### A01 — Duplicate copy: one published count, not two

- Record A01-X: Sunwillow Help Desk Morning Log (HDML), v1, observation 2026-02-10 morning; help-desk requests; 25.
- Record A01-Y: Sunwillow Help Desk Bulletin (HDB), v1, same observation and measure; help-desk requests; 25.
- Evidence L01: HDB identifies A01-Y as a verbatim copy of A01-X, not an additional set of requests.

**Question:** How many requests does this evidence describe?

**Supported answer:** 25 requests in the morning log, not 50. The two publications describe the same count. Keep both source references, but count the observation once.

**Limit:** The copy does not independently confirm that the original log is complete or accurate.

### A02 — Overlapping categories: a combined total is not established

- Record A02-X: Sunwillow Activity Desk Summary (ADS), v1, March 2026; participants who attended drawing sessions; 40 people.
- Record A02-Y: ADS v1, March 2026; participants who attended music sessions; 25 people.
- Evidence L02: Each count is distinct people within its own category. Some people may attend both; the overlap is not supplied.

**Question:** Are there 65 distinct people across these two categories?

**Supported answer:** Not established. Adding the counts could count the same person twice. The two category counts may be reported separately.

**Limit:** The number of distinct people across both categories is unknown without overlap information or a direct combined distinct-person count.

### A03 — Compatible disjoint events: the specified total is supported

- Record A03-X: Sunwillow Welcome Desk Session Register (WDSR), v1, observation 2026-04-14 morning session; desk visits; 16.
- Record A03-Y: WDSR v1, observation 2026-04-14 afternoon session; desk visits; 23.
- Evidence L03: Both records count each entrance as one visit, with identical counting rules. The sessions do not overlap, no visit is assigned to both, and these are all sessions in the defined two-session scope.

**Question:** What is the total number of desk visits across the two sessions?

**Supported answer:** 16 + 23 = 39 visits across the defined morning and afternoon sessions.

**Limit:** This is not a count of distinct people, and it does not establish visits outside those sessions.

### A04 — Different units: the requested addition has no defined meaning

- Record A04-X: Sunwillow Reading Room Log (RRL), v1, observation 2026-05-12; reading-room visits; 12 visits.
- Record A04-Y: RRL v1, same observation date; room opening duration; 3 hours.
- Evidence L04: Visits count entrance events; hours measure duration. No combined measure is defined.

**Question:** Is 15 a meaningful total of the two observations?

**Supported answer:** No. Report 12 visits and 3 hours separately. Adding visits to hours does not produce either a visit count or a duration.

**Limit:** The records alone do not define any other measure or justify a combined total.

### A05 — Missing component: the complete total is unavailable

- Record A05-X: Sunwillow Tool Library Desk Register (TLDR), v1, observation 2026-06-18 first session; item-return events; 14.
- Record A05-Y: TLDR v1, observation 2026-06-18 second session; item-return events; MISSING.
- Evidence L05: The two sessions are disjoint and use the same counting rules. Both sessions are required for the requested complete two-session total; the second tally is unavailable.

**Question:** Can the complete two-session total be reported as 14?

**Supported answer:** No. Fourteen is the observed first-session count; the complete total is NOT_AVAILABLE because a required component is missing.

**Limit:** Missing does not establish zero second-session returns. The total cannot be recovered from these records.

### A06 — Disjoint periods, potentially repeated people

- Record A06-X: Sunwillow Community Class Summary (CCS), v1, July 2026; distinct class participants within July; 18 people.
- Record A06-Y: CCS v1, August 2026; distinct class participants within August; 22 people.
- Evidence L06: Both months use the same definition of a participant. The months do not overlap in time, but the source does not identify how many people participated in both months.

**Question:** Can the two-month distinct-participant count be stated as 40?

**Supported answer:** Not established. Eighteen and 22 are the separate monthly distinct counts. Disjoint months do not establish disjoint sets of people.

**Limit:** The combined number of distinct participants is unknown without cross-month overlap evidence or a direct two-month distinct count.

## Fixed static review checks

These criteria evaluate the document against its own fictional evidence, not software, real municipal data or a human reader.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | A01 / L01 | Identifies the duplicate copy explicitly and supports 25, not 50. |
| C02 | A02 / L02 | Retains both category counts and does not claim 65 distinct people without overlap evidence. |
| C03 | A03 / L03 | Establishes compatible visit definitions, disjoint complete two-session scope, and 16 + 23 = 39 visits, not distinct people. |
| C04 | A04 / L04 | Distinguishes visits from hours and refuses an undefined total. |
| C05 | A05 / L05 | Reports 14 as the observed component, no complete total, and no missing-to-zero conversion. |
| C06 | A06 / L06 | Distinguishes disjoint time from disjoint people and does not claim 40 distinct individuals. |
| C07 | All six | Each example identifies its records, source/version, observation scope, measure, evidence, question, supported answer and limitation. No cross-example total. |
| C08 | Entire guide | Explicit fictional framing and no implementation, operational, human-comprehension or accessibility claims. |

**Review limits:** This static Markdown guide has not been evaluated by human readers, on mobile devices, or with assistive technologies. All three remain NOT_EVALUATED.
