# Mock Ops acceptance receipt · review draft v0

**Synthetic only · unexecuted · admission closed.** This is a proposed fixture
contract. No supervisor, executable, service, account or provider was observed.
The two evidence sources below are authored examples. Matching them cannot
establish independence, crash recovery, cancellation, actual spend or readiness.

## Review bundle

The input is `halt-after-ack.case.json.fixture`. The expected receipt is
`halt-after-ack.expected.json.fixture`. Both are synthetic.
The example models a crash just after an acknowledged stop. The fixture
reports flat balances on both sides and zero external activity. The operator
halt still wins.

## Run the offline check

From the repository root with the local Go toolchain, run

```sh
GOTOOLCHAIN=local GOPROXY=off go test -count=1 -v ./deploy/fixtures/ops-restart
```

`receipt_test.go` embeds only the two named records. It checks the case digest,
validates the acknowledged halt and compares the entire derived receipt byte
for byte. The fixed JSON representation includes field order, indentation and
the final newline. The verifier accepts no runtime input and emits no records.
Its success line is `SYNTHETIC_ONLY UNEXECUTED NOT_BUILT OPERATOR_HALT CLOSED`.

`negative_test.go` exercises the validation rules directly on in-memory
mutations, separately from the digest check. It also tests a valid 59,999 ms
variant that must still fail the original byte pin. Only H is supported.
Idle, crash review and authorized clearance remain proposals. Passing these
tests provides no evidence of a real restart, durable storage or permission
to resume.

| Pin | Expected value |
| --- | --- |
| Source commit | `12d4468dd1f50f7ff85a00944041329918b2ff67` |
| Git tree | `ca8af7c67d54882a6033d92898ec78f60c3c0c53` |
| Case SHA-256, exact UTF-8 bytes including final LF | `e4328f8e1d69153a17ec7921cef1d14c01b462f410899c5a2002370744472875` |
| Fixed reference clock | `2026-12-31T15:00:25.000Z` |

The reviewer supplies the pins, clock and expected disposition independently.
The sample has no binary. A later executed offline trial needs a separate
version and a trusted build manifest binding the exact binary SHA-256, build
inputs and source commit/tree to both observations. Reject a missing or
mismatched build there. Never promote this example by changing its labels.

## Proposed checks, in order

1. **Envelope.** Accept only these exact schemas, key sets at every depth,
   JSON types and fixed source labels. Limit each JSON file to 8 KiB UTF-8.
   Reject duplicate or extra keys, invalid or nonfinite numbers, unexpected
   nulls, free text and any real, paper or live source. No host, PID, path,
   account, order, secret, environment or raw log fields. On failure return
   only a fixed failure code. Never echo input or publish a partial receipt.
2. **Provenance.** Verify case bytes against the trusted digest before use.
   Match both revision fields to the pinned commit, both case labels to the
   preselected trial, and both prior generations. Require a positive safe
   integer generation advancing exactly once, exclusive ownership and a valid
   checkpoint. Require distinct mock-supervisor and mock-store sources.
   In a future trial an independent fresh reader must reopen the same private
   fixture after process exit. A PID, systemd status, UI snapshot or in-memory
   stop acknowledgment cannot substitute for that read.
3. **Clock.** Use canonical UTC milliseconds. Require before < exit < reopen
   < after ≤ pinned reference. Every observation must be 0–59,999 ms old
   at that reference, including any stop or clearance events. This short
   window is a fixture choice only. Never accept a caller-shifted clock.
4. **Stop and recovery.** Derive the disposition from the trace and store,
   independently of the case name and expected answer. Require opening snapshot <
   durable stop commit < acknowledgment < exit for a stop trial. An acknowledged halt must still be latched on reopen. Losing it is
   a failure even if the supervisor reports healthy. For trials without a
   stop, both stop timestamps must be null and the latch explicitly false.
   Do not infer clearance from a clean exit, rollover or a breaker reset.
5. **Flat close.** The two ledger snapshots belong to one sealed synthetic
   case. Require zero open orders, zero positions and no pending reconciliation
   at both boundaries. Use positive, canonical USD strings with at most 12
   whole digits and exactly two decimals. Subtract in integer cents. These
   no-activity cases require zero change. Any discrepancy or missing amount
   blocks closeout. Never infer equity from a request, fill or high-water mark.
   A pending intent at reopen still blocks closeout even if ledger counts are
   zero. Preserve that intent for review.
6. **Clearance.** With decision `none`, require null time, persisted false and
   an unchanged latch. The separate `explicit-mock-clear` variant requires
   a prior acknowledged halt, an initialized synthetic control fixture,
   independently supplied mock authorization for this case and generation,
   no breaker, no pending intent, no reconciliation due and verified flat snapshots.
   Require after < clearance time ≤ reference, persistence and an independent
   mock readback of latch false. Supply authorization, initialization and
   readback as independent test inputs, never as self-attested permission. Retain the original restart disposition.
   Neither variant permits automatic resumption.
7. **Side effects.** Require all six monitor counts present as integer zero.
   Booleans, strings and missing counters fail. Zero fixture spend cannot
   establish a provider cap. Keep cap evidence unavailable and admission
   closed. Compare the complete derived allowlisted receipt to the reviewed
   expectation. A negative test can pass by rejecting its input. It cannot
   produce a successful closeout.

## Focused verification vectors

Only H is supplied as JSON. The remaining rows specify independent mutations
for review. For semantic tests pin each variant separately so a hash mismatch
cannot mask a broken rule. Never derive a trusted digest from the received file.

| Trial | Change or observation | Required result |
| --- | --- | --- |
| H | Supplied halt, abrupt exit, latch survives | `OPERATOR_HALT`, no clear, closed |
| I | Normal exit, clean checkpoint, no stop, no latch, no unfinished work | `CLEAN_IDLE`, remain idle |
| C1 / C2 | Abrupt exit without stop or latch before / after mock intent persistence | `CRASH_REVIEW`, respectively absent / pending intent. At most one read-only assessment. No replay, resume or clean closeout |
| L | Halt survives rollover or healthy supervisor report. Separately drop the acknowledged latch or reverse commit and acknowledgment | Halt wins in the first case. Reject lost or premature acknowledgment |
| E | Independently authorized explicit mock clearance after flat close, then repeat with no authorization, a breaker, pending reconciliation or absent readback | Only the fully evidenced variant records clearance. Admission stays closed |
| F | Nonzero orders or positions on either side, pending reconciliation, missing equity, unexpected one-cent drift | Reject closeout |
| T | Oldest reading aged 59,999 / 60,000 ms, future time, reordered events or shifted clock | Only the in-window, ordered case qualifies |
| P | Wrong build, altered bytes, different generations, reused source, second owner, failed or corrupt store read | `UNKNOWN`, reject and retain the last confirmed halt separately |
| Z | Omit each counter, change it to false, or set it to one | Reject each case, including paid usage or credential reads |
| R | Duplicate key, truncated JSON, private canary, unknown field, real source label or substituted expected result | Reject without reflecting private input |

Use `UNKNOWN` for uncertain classification and withhold the receipt on invalid
evidence. This review addresses only the offline contract.
Any real paper qualification requires separate authorization,
a separate evidence format and a supervised decision. No activation follows.

## Source anchors at the pinned commit

- [Runbook restart assertions](https://github.com/Zkrausman/Gelt/blob/12d4468dd1f50f7ff85a00944041329918b2ff67/deploy/paper-runner-operations.md#L82-L120)
- [Observer fence is process-local](https://github.com/Zkrausman/Gelt/blob/12d4468dd1f50f7ff85a00944041329918b2ff67/docs/specs/Offline-Shadow-Observer-Local-Stop-and-Recovery.md#L35-L43)
- [Narrow subprocess lockout proof](https://github.com/Zkrausman/Gelt/blob/12d4468dd1f50f7ff85a00944041329918b2ff67/docs/specs/Shadow-Paper-Runner-Reconciliation-Lockout.md#L13-L32)
- [M18 preflight](https://github.com/Zkrausman/Gelt/blob/12d4468dd1f50f7ff85a00944041329918b2ff67/cmd/gelt/shadow_runner_paper.go#L603-L647) checks before submission. It supplies no paired closeout receipt.
- [Advisory provider gate](https://github.com/Zkrausman/Gelt/blob/12d4468dd1f50f7ff85a00944041329918b2ff67/pkg/ai/responses_boundary.go#L222-L229)
