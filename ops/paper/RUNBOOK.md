# Supervised Barbell Paper rehearsal

**Preparation only.** These uninstalled user templates can produce an offline
plan. The default planner stays offline. Its non-dry mode replays scripted
fixtures. A separate approved snapshot mode can read Paper over TLS.
No switch here starts an actual soak or authorizes spend.
No environment file is sourced. Keep Tier 3 locked.

## Decision gates

1. Obtain Zack's recorded clearance of Owner Decision Packet #1. Record the
   accepted shadow evidence, revision and limits. An open question means Stop.
2. Obtain separate, explicit Packet #2 approval for the supervised Paper vs
   Shadow comparison. Record the named operator, exact revision, Paper account
   identity, approved instruments, UTC window, comparison set, 10 bps limit,
   cash and breaker thresholds, protected BTC and rollback authority. Verify
   the approval out of band. A file alone cannot prove who approved it.
3. Match the exact inputs below to that decision. An authorized operator may
   supply the private approval marker for that manifest only. Recheck the
   decision on every change or expiry. Never copy approval to a new cycle.
4. A broker-connected runner, a state publisher and any host installation
   require separate review, offline restart and reconciliation drills, and
   explicit authorization. Until then stop after the synthetic rehearsal.

## Separate read-only snapshot gate

This describes a future authorized read. Do not run the producer in tests,
CI, during rehearsal or under the templates. No broker access is authorized
by this document. Use a separate private directory with the same absolute
path, ownership, mode, link and parent safeguards described below.

- Its `manifest.json` has the four policy fields below (origin, lock, route,
  floor) plus `"purpose":"fetch-snapshot"` in place of the two file hashes.
  Require a dedicated, current `OWNER_APPROVED` bound to those exact bytes
  using the packet and window below. Never reuse a planning marker.
- Its `paper.env` contains exactly three LF-separated assignments. Use
  `APCA_API_BASE_URL=https://paper-api.alpaca.markets`, `APCA_API_KEY_ID`
  and `APCA_API_SECRET_KEY`. Values must be 1–256 printable non-space ASCII
  characters. No shell evaluation, exports, quotes around values, duplicate
  keys or extra lines. Never put secrets in the command line or logs.
- The only optional entry is an existing private `snapshot.json`. After
  separate clearance, the preflight arguments are `--state-dir DIR
  --fetch-snapshot`. The matching planner arguments are `--fetch-snapshot
  --state-dir DIR --out snapshot.json`. No fixture flags or false dry-run.
  Go independently rechecks the gate for each read and before publication.
- Only account, positions and open orders are read. The three responses
  are sequential. Confirm account identity and quiescence independently.
  Cash excludes full open buy commitments, including partially filled buys.
  An unpriced buy or potentially incomplete page stops publication. Never
  treat a prior file as new after failure. Preserve the raw BTC inventory.
  Move only verified snapshot bytes into a separate frozen offline packet,
  recalculate its hashes and obtain separate approval before a cycle.

## Offline private input contract

Use an absolute, non-symlink path with trusted parents. Keep the state
directory and its optional journal directory owned by the invoking user at
0700. All files must be private, single-link, owned regular files at 0600.
Use a dedicated root and reject unexpected entries. Dates use UTC whole
seconds like `2025-07-02T13:30:00Z`. Hash exact file bytes with SHA-256
and use lowercase hexadecimal. Freeze writes during checks.

- `paper.env` must be empty. Only metadata is inspected. Never stage keys.
- `receipt.json` is the active locked `gelt.barbell.forward.v1` invvol
  receipt (volcap-lowvol or lowvol-capped-core). For collared claims also
  supply the opening [FLEET-800](../../docs/specs/FLEET-800.md) `quotes.json`
  and bind its exact hash as `quotes_sha256` in the manifest. Health accepts
  whole-second UTC quotes at the standard 20 bps threshold. Stop on stale,
  missing, crossed or wide quotes. Calibrated floors are outside this audit.
  Limit claims use nine-place `qty` and `limit_price` at the opposite touch.
  Require the original deterministic ID and byte-identical buy sleeve copy.
  `snapshot.json` is the frozen pre-cycle account snapshot from
  [FLEET-796](../../docs/specs/FLEET-796.md) with net free cash, current
  positions and pending buys. Require a snapshot at most 300 seconds old
  and within 24 hours of the UTC decision bar. The planner performs the
  full calendar, field-order and trading-rule validation.
- `manifest.json` contains only `origin` equal to
  `https://paper-api.alpaca.markets`, `tier3_locked` true, `route`
  equal to `ROUTE_SHADOW_ONLY`, `OwnerBTCFloor` equal to the string
  `0.000207247`, `receipt_sha256`, `snapshot_sha256` and, only for a collared
  packet, `quotes_sha256`. Include `sleeve_budget_sha256` exactly when
  `sleeve-budget.json` is present. Hash its exact bytes, including any
  trailing newline, before binding the approval and journal metadata.
- `OWNER_APPROVED` contains only `packet` equal to
  `SUPERVISED_PAPER_SOAK_2`, `manifest_sha256`, `approved_at` and
  `expires_at`. Start is inclusive and expiry exclusive, at most 24
  hours apart. A malformed or expired marker always fails.

## Virtual $500 sleeve on a larger account

For opening equity above $500, supply a separate `sleeve-budget.json`.
Both gates refuse a missing or unbound ledger. The private file must be a
single-link regular file owned by the operator at 0600. No symlinks.
The file is optional at or below $500. Never combine the flag with an
inline opening ledger. Keep the fetch directory free of planning files.

For a synthetic empty strategy book, the entire ledger can be

```json
{"initial_usd":"500.00","realized_pnl_usd":"0.00","fees_paid_usd":"0.00","positions":[]}
```

Use the [FLEET-816 ledger](../../docs/specs/FLEET-816.md) field order and
quoted decimals. Omitted initial capital defaults to $500. Keep each net
position's remaining basis separate from cumulative fees. For example,
after a $200 BTC partial fill at $100,000 with a 25 bp fee paid in BTC,
the position is `{"symbol":"BTC/USD","qty":"0.001995","cost_basis_usd":"199.50"}`.
Add $0.50 to fees. The account must still include the 0.000207247 BTC
owner floor, so the total in this example is 0.002202247 BTC.

Preflight and health require virtual cash of at least $50 and equity
strictly above $425. They also retain the account and receipt gates.
A refusal stops new entries. Preserve all outstanding claims and the
original trigger. Use the separate offline simulator to rehearse settlement
and priority exits. A pending cancellation is not terminal evidence.

For this packet use the explicit command below in place of the small-book
planner example. The uninstalled service template has no sleeve flag.
Do not use it for large accounts.

```sh
python3 -BES ops/paper/preflight.py --state-dir "$fixture" --dry-run=true
"$planner" --forward "$fixture/receipt.json" --snapshot "$fixture/snapshot.json" \
  --sleeve-budget "$fixture/sleeve-budget.json"
```

Use a dedicated private fixture journal for offline `--dry-run=false`.
Supply only scripted lookups and reconcile the original order IDs. If
`--post-snapshot` reflects fills, append the corresponding updated
`sleeve_budget` object inside that later snapshot. An omitted post
ledger reuses the opening file and must still match the inventory and
cash changes. No flag authorizes broker execution.

## Dry-run smoke check

From the checkout root, use an isolated synthetic directory and a reviewed
local planner binary. No credentials, approval or unit activation are
needed for these checks. The test suite constructs its own temporary roots.

```sh
python3 -B -m unittest discover -s ops/paper -p 'test_*.py' -v
python3 -BES ops/paper/preflight.py --state-dir "$fixture" --dry-run=true
"$planner" --dry-run=true --forward "$fixture/receipt.json" --snapshot "$fixture/snapshot.json"
```

Expect `{"ready":true}`, the exact Paper origin, a locked plan and no
broker activity. Preflight with `--dry-run=false` only checks the additional
approval gate. Neither Python command changes state. Treat any nonzero exit,
missing output or unexpected plan as Stop.

## Future supervised start and monitoring

After all gates, the operator must confirm no outstanding or uncertain
orders, reconcile the original account, and check the input hashes and
marker before starting one authorized cycle under direct observation.
Use only a separately approved runner. The templates expect reviewed
artifacts under `%h/.local/libexec/gelt-barbell-paper` and a private state
root under `%h/.local/state/gelt-barbell-paper`. Both templates require
the marker. The service rechecks it, denies network access and plans only.
The timer targets 10:00 New York weekdays with no catch-up. The planner
decides exchange eligibility. No automatic installation or enablement.

For each frozen cycle the operator needs all three evidence entries.

- `journal/` holds up to 32 FLEET-796 claim files. Preserve each exact
  compact order under its original `bb-<40 lowercase hex>.json` name.
  Every buy needs its identical `etf-buy.json` or `crypto-buy.json` copy.
  Cumulative BTC sell claims must leave 0.000207247 BTC in both total
  and available pre-cycle inventory without counting new buys.
- `drift.json` is the latest `--audit-paper-drift` output on paired,
  normalized 1x fills. Use the original client IDs as idempotency keys,
  without optional strategy or bar fields. Require one matched fill per
  order after aggregation. A pending or uncertain order prevents clearance.
- `journal.json` holds `tier3_locked` true, `breaker_latched` false,
  `manifest_sha256`, `drift_sha256`, `journal_sha256`, `claims_utc`,
  `drift_utc`, `heartbeat_utc`. Hash the concatenation of one ASCII row
  per journal file, sorted by filename, including sleeve copies. Each row
  is the filename, one space, its SHA-256 and one LF. Require ordered
  claims, drift and heartbeat times within the last 300 seconds. The
  journal files, metadata and drift file must also have fresh mtimes.
  All evidence times must fall inside the approved window.

Run `python3 -BES ops/paper/healthcheck.py --state-dir "$fixture"` on
each published cycle and before any continuation. Require exit 0 and
`{"healthy":true}`. The operator must independently verify provenance and
watch the heartbeat continuously. A new heartbeat alone cannot refresh old
claims. Stop for any gap, torn claim, stale input, median absolute total
drift above 10 bps (`SLIPPAGE_DRIFT`), free cash below $50, equity at or
below $425 or any breaker latch. Never clear a latch on a rebound.

## Kill switch and rollback

1. Block new grants and revoke the approval marker immediately. Stop and
   disable any separately authorized timer, stop the service and confirm
   both inactive. Marker removal alone cannot stop a running process.
2. Preserve the journal, hashes, approvals and error evidence. Stop and
   expiry leave GTC orders and uncertain holds outstanding. Reconcile each
   original client ID, orders, terminal states, partial fills, fees, holds
   and balances with the approved Paper operator. Cancel only identified
   Paper orders with explicit authority. Never delete a claim to retry.
3. Under separate flatten authority, target zero strategy exposure only.
   Preserve 0.000207247 BTC from both total and available inventory, honor
   fees, $10 crypto minimum and ETF sessions. Escalate dust, closed sessions
   and unknown balances. Confirm positions and cash independently before
   releasing holds. Record the incident and require renewed approval.
4. Never contact a live origin, including POST or DELETE. Never touch
   owner BTC, route real money, trade live options below $2,500 or treat
   reaching that amount as permission. All live activity remains locked.

## Assemble unsigned Stage 2 Packet #2 offline

Use a clean Linux checkout and trusted offline builds of `gelt-barbell-paper`
and `gelt-execsim` from its HEAD. Set `bin` to their absolute private directory
(0700, binaries 0700). Use a fresh private parent outside the checkout.
The drill needs strace, setpriv with Landlock and seccomp, and libseccomp.
It uses synthetic fixtures only, with no broker, credentials, historical
feed, holdout, service or supervised window.

```bash
set -euo pipefail
umask 077
work=$(mktemp -d /tmp/gelt-stage2-XXXXXXXX)
python3 -IS ops/paper/stage2_assemble.py --bin-dir "$bin" --out-dir "$work/packet" > "$work/manifest.stdout"
```

### Verification checklist

1. Require exit 0 and `cmp "$work/manifest.stdout" "$work/packet/packet2-manifest.json"`.
   Save the manifest digest and the three source pins independently at creation.
   On failure, discard the interrupted generation and start with a fresh path.
2. Run the read-only seal verifier from the checkout root.

   ```bash
   python3 -IS ops/paper/verify_packet2_seal.py --bundle-dir "$work/packet"
   ```

   Require exit 0 and `verified: true`. Compare the returned
   `manifest_sha256` and `git_rev` with the independently saved manifest
   digest and trusted build revision. An unsigned bundle cannot authenticate
   its own origin. The verifier reads only the admitted generation and
   checks every manifest entry, the recovery transcript and the exact
   directory inventory. A refusal stops review. Preserve the original
   generation and pins for diagnosis.

   Current v1 has no build version or generation time. Use
   `--expected-build-version VERSION` only when version evidence exists.
   For a timestamped manifest, supply `--as-of-utc 2025-07-04T00:00:00Z`
   (example clock) and optionally `--max-age-hours 24`. Require
   `age_checked: true` if an age bound is needed. See
   [FLEET-879](../../docs/specs/FLEET-879.md) for the precise checks.

3. Inspect both files in `review/` for all 12 checks, the original pins and
   `READY_FOR_OWNER_REVIEW`. Require adverse HOLD and healthy PASS in
   `evidence/soak.json`. Check `recovery.json` for eight closes, eight refusals,
   two dust deferrals, zero drift and `NOT_QUALIFIED`. The selector labels
   in-process mock lookups only.
4. Inspect `confirmed_cycle.adverse` and `confirmed_cycle.healthy` in
   `packet2-manifest.json`. Each must match its own final GLD sell ID in
   `evidence/soak.json`, with one match, no unmatched shadow, no failure,
   10 bps absolute drift and zero fee difference. Require intended and
   filled amounts of $225.00 adverse and $75.00 healthy. Both must show
   `exposure_completion_bps: "10000.00"`, `exposure_shortfall_bps: "0.00"`
   and `unfinished_notional_usd: "0.00"`. A rounded percentage alone
   cannot prove an exact fill. Reject a missing or inconsistent receipt.
5. Require `signoff: "UNSIGNED"`, `activation: false` and `tier3_locked: true`.
   Keep the entire generation frozen. A new run can have different source
   identities and hashes. Never replace the pins on received evidence.

### Evidence behind the manifest

The assembler passes checkout HEAD to the drill and health summary.
The drill runs `ops/fleet/morning_pipeline.py` internally
on the original healthy shadow tree and pinned Packet #2 before cleanup.
Inside `evidence/` it retains healthy inputs under `morning/packet2/`, adverse
inputs under `adverse/`, and five opening files for each day and track
under `sessions/`. A morning PASS alone cannot qualify a generation.
Its locks describe the review policy. The summary and gate also check
the raw fixed and inverse receipts for $225 per sleeve and $50 reserve.

The assembler keeps each original synthetic publisher journal in private
scratch long enough to run the [confirmed-cycle audit](../../docs/specs/FLEET-869.md)
against the final session's shadow quote. The audit has read-only access
and no network. Only the receipts enter the unsigned manifest. Scratch
journals are discarded. The receipts cover July 2, 2025 only. Full completion
on the final adverse sale does not clear the earlier partial fill or HOLD.

The summary rechecks both tracks and the final healthy manifest before
creating a new 0600 file. The expected adverse partial fill, crash replay,
$425 trip and persistent breaker HOLD must remain visible. Healthy must
pass independently. The ordinary single-cycle health CLI is unchanged.

The [Stage 2 gate](../../docs/specs/FLEET-855.md)
requires all 12 checks to pass for exit 0, `READY_FOR_OWNER_REVIEW`.
Gate exit 1 means HOLD. Read `stage2-gate.md` and `stage2-gate.json`
together in `review/`. Both outcomes remain unsigned with activation false
and grant no approval, spending or trading authority.
