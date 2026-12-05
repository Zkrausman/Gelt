# Educational guide: reading timestamp spacing and observation gaps

**Scope:** Static human-facing teaching material. Every municipality, source, record, timestamp and value below is invented. No actual municipal records, financial data, provider behavior or Gelt behavior is represented. No execution or live activity is authorized.

## Read the timestamp together with its purpose

A timestamp may identify when an observation occurred, when a recording was scheduled, or when a record was released. These are different concepts. A chronological listing can help identify spacing and apparent gaps, but does not itself establish the intended observation schedule, record completeness or the meaning of a duplicate timestamp.

For this guide, all timestamps are fictional local calendar labels; within each case, observation times occur on the same stated date and use the same fictional clock. The examples do not infer a time zone, UTC offset or daylight-saving rule. No cross-case comparison or total is intended.

## Six independent fictional examples

The municipality of Poppy Reach and all sources below are fictional. Each case identifies exact records, the source's stated purpose or selection rule, a supported interpretation and a limitation.

### T01 — Regular planned spacing with an absent scheduled record

- Source: Community Hall Headcount Sheet (CHH) v1; 2026-02-12; people present at the observation instant.
- Record T01-A: 09:00; 14 people.
- Record T01-B: 09:15; 16 people.
- Record T01-C: 09:45; 12 people.
- Evidence M01: The fictional sheet was intended to record at 09:00, 09:15, 09:30 and 09:45; no 09:30 record or explanation is supplied.

**Supported reading:** Adjacent recorded timestamps are 15 and 30 minutes apart. The planned 09:30 observation is absent from the supplied sheet.

**Uncertainty:** Its count and reason for absence are unknown. Nothing establishes zero people at 09:30, nor a value interpolated between 16 and 12.

### T02 — Irregular event timestamps without a periodic schedule

- Source: Information Desk Request Ledger (IDR) v1; 2026-03-08; individual request arrivals.
- Record T02-A: 10:02; request R-41.
- Record T02-B: 10:09; request R-42.
- Record T02-C: 10:29; request R-43.
- Evidence M02: A row is intended to be created when a request arrives. The source does not prescribe a fixed time interval or establish complete capture.

**Supported reading:** The recorded events are 7 and 20 minutes apart. Those irregular intervals do not themselves demonstrate a missed scheduled observation, because no periodic schedule is stated.

**Uncertainty:** The evidence does not establish whether all requests were captured or whether other requests arrived between these recorded events.

### T03 — Equal timestamp, different subjects

- Source: Reading Room Door Status Sheet (RDS) v1; 2026-04-16; door status at the observation instant.
- Record T03-A: 11:00; East Room; open.
- Record T03-B: 11:00; West Room; closed.
- Evidence M03: Each record identifies a separate room; the source intentionally observes both rooms at the same scheduled time.

**Supported reading:** Both records have an equal observation timestamp but describe different subjects. Both must remain visible; equal timestamps alone do not establish duplicate records.

**Uncertainty:** These statuses describe the two rooms at the recorded instant only, not either room's status throughout the morning.

### T04 — Equal timestamp and subject with unresolved relationship

- Source: Recreation Desk Counter Sheet (RDC) v1; 2026-05-21; people present at the recreation desk.
- Record T04-A: 14:20; Main Desk; 9 people.
- Record T04-B: 14:20; Main Desk; 11 people.
- Evidence M04: Both rows appear in the same release. No duplicate-copy annotation, replacement notice, finer time resolution or counting-method explanation is supplied.

**Supported reading:** The records have equal displayed times and subject and disagree in their stated counts. Preserve both identifiers and label the relationship unresolved.

**Uncertainty:** The evidence does not establish whether one row is a correction, a distinct observation at finer time resolution or an error. Do not discard a row based on timestamp or assume either count is authoritative.

### T05 — Row order differs from chronological observation order

- Source: Workshop Queue Length Log (WQL) v1; 2026-06-10; people waiting at the observation instant.
- Record T05-A (first listed row): 13:30; 4 people.
- Record T05-B (second listed row): 13:10; 6 people.
- Record T05-C (third listed row): 13:20; 5 people.
- Evidence M05: The stated field is observation time. No reason for the supplied listing order is documented.

**Supported reading:** Listing the observations chronologically gives T05-B, T05-C, T05-A (13:10, 13:20, 13:30), with 10-minute intervals. Keep the original row order as published evidence; a chronological reading is not a correction to the source.

**Uncertainty:** The order alone does not establish late arrival, data-entry error, completeness or the reason for the original listing.

### T06 — Explicit missing value differs from an absent record

- Source: Public Courtyard Temperature Note (PCT) v1; 2026-07-14; temperature in degrees Celsius at the observation instant.
- Record T06-A: 08:00; 19 °C.
- Record T06-B: 08:30; MISSING (explicitly labeled unavailable).
- Record T06-C: 09:30; 22 °C.
- Evidence M06: Intended observation labels are 08:00, 08:30, 09:00 and 09:30. The source includes a missing-value row at 08:30 but no row at 09:00.

**Supported reading:** At 08:30 an explicit record exists without a numeric value. At 09:00 the expected record itself is absent. The two numeric recorded observations are 90 minutes apart; adjacent supplied record timestamps are 30 and 60 minutes apart.

**Uncertainty:** Neither gap determines the actual temperature at 08:30 or 09:00. Do not insert a zero, estimated value or unstated reason for either.

## Fixed static review checks

These checks evaluate only the written fictional evidence. They are not software tests or results from human readers.

| Check | Evidence | Acceptance criterion |
|---|---|---|
| C01 | T01 / M01 | Identifies 15- and 30-minute recorded spacing, the explicitly planned absent 09:30 record, and no invented value. |
| C02 | T02 / M02 | Identifies 7- and 20-minute intervals; no periodic missing-observation or completeness claim follows from event spacing alone. |
| C03 | T03 / M03 | Retains both equal-timestamp records because subjects differ; no status extrapolation. |
| C04 | T04 / M04 | Retains both same-subject records and their different counts; no unsupported duplication, revision or authority finding. |
| C05 | T05 / M05 | Chronological order B, C, A with two 10-minute intervals; original listing acknowledged, no cause inferred. |
| C06 | T06 / M06 | Distinguishes explicit MISSING at 08:30 from absent 09:00 record; 90-minute numeric spacing versus 30/60-minute row spacing; no fabricated values. |
| C07 | All six | Each case identifies source/version, date, measure, record IDs, evidence, supported reading and uncertainty; no cross-case combination or timezone inference. |
| C08 | Entire guide | Fictional scope explicit, no actual behavior or implementation assertion, no human-comprehension or accessibility claim. |

**Review limits:** Human comprehension, mobile rendering and assistive-technology compatibility are NOT_EVALUATED.
