# Educational guide: reading corrections, withdrawals and unresolved source conflicts

**Scope:** Standalone static teaching material. Every place, source, notice, record and value here is invented for this guide. No actual municipal records, provider behavior, financial data or Gelt behavior is represented. The examples neither authorize execution nor resolve existing documentation unknowns.

## Read the notice before choosing a value

A correction is an explicit statement connecting a replacement to an earlier record. A withdrawal is an explicit statement that a record should no longer be used as published; it does not necessarily supply a replacement. A conflict is an unresolved disagreement between records that appear to describe the same thing. A newer release date, a larger count or a familiar source name is not by itself evidence that one record supersedes another.

When reading a notice, look for the exact record identifier, the source and version, the measure and observation period, and what the notice actually changes. Keep earlier records available as historical evidence; do not silently alter them. When the notice does not settle a question, describe the uncertainty instead of choosing a value by guesswork.

## Six fictional cases

All examples concern the invented municipality of Marigold Bay. Each case is self-contained; records from different cases are not a combined dataset. Source acronyms and notice IDs identify invented documents within this guide only. Observation months are calendar months; release dates indicate publication, not observation.

### S01 — Explicit replacement: the corrected count is identified

- Record S01-A: Community Hub Log (CHL) v1, released 2026-05-04; April 2026; workshop attendances; 48.
- Record S01-B: CHL v2, released 2026-05-09; same measure and observation month; 46.
- Notice N01 (CHL v2): "S01-B replaces S01-A; two duplicate sign-ins were removed."

**What can be concluded:** The source explicitly identifies 46 attendances as the corrected count for April. The original published count was 48. Do not add them.

**What remains uncertain:** The notice does not independently establish that every remaining sign-in is accurate.

### S02 — Withdrawal without replacement: the count is unavailable

- Record S02-A: Courtyard Event Register (CER) v1, released 2026-06-03; May 2026; event attendances; 31.
- Notice N02 (CER v2, released 2026-06-08): "Withdraw S02-A; the register was incomplete. No replacement count is supplied."

**What can be concluded:** The historical publication stated 31, but the source withdrew it. There is no current replacement count in the supplied evidence.

**What remains uncertain:** The actual attendance count is unknown. Neither 31 nor zero can be presented as the corrected count.

### S03 — Withdrawal with separate replacement: the notice links the two

- Record S03-A: Museum Desk Sheet (MDS) v1, released 2026-07-02; June 2026; entries; 73.
- Notice N03 (MDS v2, released 2026-07-06): "Withdraw S03-A. Use S03-B as the replacement for June entries."
- Record S03-B: MDS v2, released 2026-07-06; June 2026; entries; 71.

**What can be concluded:** The explicit notice withdraws the old count and identifies 71 entries as its replacement. Preserve the original and notice as historical evidence.

**What remains uncertain:** The notice does not explain why the original count was withdrawn.

### S04 — Two sources disagree: publication order is not authority

- Record S04-A: Arts Hall Counter (AHC) v1, released 2026-08-04; July 2026; hall entries; 96.
- Record S04-B: Arts Hall Summary (AHS) v1, released 2026-08-07; July 2026; hall entries; 101.
- Evidence N04: Both sources describe July hall entries. Neither identifies the other record as erroneous or superseded; no reconciliation is supplied.

**What can be concluded:** Two apparently comparable publications disagree. Identify both sources and values and label the discrepancy unresolved.

**What remains uncertain:** Which count, if either, is correct, and whether their counting methods were truly equivalent. Do not choose 101 merely because it was published later.

### S05 — Apparent conflict: different counting scopes explain the difference

- Record S05-A: Recreation Pavilion Sign-in (RPS) v1, released 2026-09-03; August 2026; morning-session attendances; 20.
- Record S05-B: Recreation Pavilion Register (RPR) v1, released 2026-09-05; August 2026; all-session attendances; 34.
- Evidence N05: The sign-in counts only morning sessions; the register covers morning and afternoon sessions. No replacement notice is supplied.

**What can be concluded:** The records describe different scopes, so the difference alone does not establish a conflicting count or a correction.

**What remains uncertain:** Whether the all-session register includes exactly the same morning sign-ins. Do not infer that subtraction yields a verified afternoon count or that the two publications can be added.

### S06 — Correction to a label only: unchanged value is explicit

- Record S06-A: Reading Circle Calendar (RCC) v1, released 2026-10-02; September 2026; scheduled sessions; 8.
- Record S06-B: RCC v2, released 2026-10-06; September 2026; completed sessions; 8.
- Notice N06 (RCC v2): "S06-B replaces the mislabeled measure in S06-A; the count of eight completed sessions is unchanged."

**What can be concluded:** The source explicitly corrects the measure label, not the numeric count. The original label was incorrect; eight completed sessions is the corrected statement.

**What remains uncertain:** The evidence does not establish the total number of scheduled sessions. A numerically unchanged value does not validate the earlier label.

## Fixed static review checks

These are criteria for reviewing this document's fictional evidence, not tests of any software or human reader.

| Check | Case | Evidence required to pass |
|---|---|---|
| C01 | S01 / N01 | Identifies both record IDs, same measure and period, explicit replacement of 48 by 46, and prohibits adding editions. |
| C02 | S02 / N02 | Identifies the withdrawal of S02-A and the lack of a replacement; neither 31 nor zero is presented as corrected. |
| C03 | S03 / N03 | Identifies the explicit link to S03-B and reports 71 as the replacement without inventing the reason for withdrawal. |
| C04 | S04 / N04 | Retains both values and source identities; explicitly leaves the conflict unresolved despite the later publication. |
| C05 | S05 / N05 | Distinguishes morning sessions from all sessions; does not assume a verified afternoon count or additive records. |
| C06 | S06 / N06 | Distinguishes a measure-label correction from a numeric correction; does not claim knowledge of scheduled sessions. |
| C07 | All six | Each case states what the supplied evidence supports and a distinct remaining uncertainty. |
| C08 | Entire guide | All examples expressly fictional; no Gelt label, implementation, operational behavior or human/accessibility result inferred. |

**Review limits:** The guide is a static Markdown explanation. Human comprehension, mobile rendering and assistive-technology compatibility are NOT_EVALUATED.
