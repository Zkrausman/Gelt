---
ticket: FLEET-805
issue: https://github.com/Zkrausman/Gelt/issues/622
base: 632d3402b5d1a0fbff2aaa388d3e5ac65098287c
scope: Offline options readiness and spread drag on recorded indicative chains
schema: gelt.options.readiness.v1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
---

# Options readiness audit

The audit describes indicative quotes. It makes no claim about OPRA
coverage, order fills, eligibility for promotion or expected returns.
There is no collection mode, network client or order path.

```sh
gelt-shadow-fleet -op options-readiness-audit \
  -dir "${PRIVATE:?}/chains" \
  -observed-at-file "$PRIVATE/observed.txt" \
  -contract-terms-file "$PRIVATE/terms.json" \
  -equity 2499.99 -fee 0.01 -close-dte 7 \
  -max-collateral-usd 75 -out "$PRIVATE/readiness.json"
```

Run this operation alone. Supply positive equity in USD to cent precision,
a positive fee per leg per contract per side and integer close DTE 5–14.
The optional collateral ceiling accepts $50, $75 (default) or $100.
Options remain equity-locked below $2,500. At exactly $2,500 the equity
lock clears. Tier 3 stays locked at every equity and every verdict.
All reports carry `ROUTE_SHADOW_ONLY` and `NOT_QUALIFIED`.

## Evidence boundary

Use clean absolute private paths outside repositories, with owned 0700
directories and single-link owned 0600 files. Keep both sidecars and the
optional new .json destination outside the chain directory. The private
reader checks each path component, rejects symlinks and opens files with
O_NOFOLLOW. The command prints the canonical JSON and a newline. Optional
publication stages the same bytes privately, rechecks the directory and
atomically creates the destination without replacing an existing file.

Use the [FLEET-783](FLEET-783.md) corpus format. Every canonical chain
must have a SHA-256 basename ending in .json, one explicit
`basename=RFC3339Nano-UTC` observation and verified standard terms for every
OCC. Both sidecars are mandatory. No midnight fallback is available.
The audit validates the entire corpus before computing readiness.
Bad hashes, missing or repeated clocks, duplicate slots, future quotes,
noncanonical chains and incomplete terms abort without a receipt.

## Reading the report

- Each of SPY, QQQ and IBIT has four ordered width rows ($1, $2, $3,
  $5). Entry requires 14–45 DTE and more than the closing DTE. Match
  every tested strike distance within one root, expiry and right, even
  with intervening strikes. The pooled FLEET-783 benchmark retains its
  adjacent-strike rule. Reverse near and wing for puts. Match both
  original contracts in the same UTC
  minute slot at the scheduled close. Ignore zero, stale and crossed
  quotes without bridging rejected strikes. Wide quotes remain evidence.
- Valid observations count distinct entry captures with a matched
  2×-fee debit on the grid. The date span refers to those UTC entries.
  Width statistics count matched verticals, including multiple pairs from
  one capture. Pending and missing exits stay separate. Even a $1 credit
  reserves $100 plus positive fees, beyond all supported ceilings.
- The viability evaluator supplies natural vertical markets and matched
  spread costs. Use the full entry and exit ask-minus-bid widths. Divide
  by the opening natural debit in dollars before fees. Report median
  and nearest-rank p90 as bps and percent of that collateral. Even samples
  average the middle two values. Missing metrics are null.
- The [FLEET-793](FLEET-793.md) debit frontier uses the observed average
  two-leg spread per side and entry debit as a share of gross width.
  The stressed p90 includes four fees at 2×. A complete width at or below
  150 bps reports the minimum equity needed to fund every matched debit
  plus stressed fees under the 15% cap, rounded upward to cents. The
  root minimum is the smallest such width requirement. More equity can
  fund a width but cannot reduce its quoted spread. A null minimum means
  no tested width established this bound. The separate $0.02 penny-tick
  gross bound is theoretical and grants no clearance.
- `INSUFFICIENT_OBSERVATIONS` means no width has a matched 2× sample
  without missing due exits. As in the evaluator, one complete pair can
  support a shadow screen. This is a descriptive test with no statistical
  confidence claim. `VIABLE_SHADOW_ONLY` requires a width meeting the
  stressed threshold and current cap, both fee tiers clearing for that
  same width, and the pooled small-account evaluator clearing for the
  root. Other roots with complete evidence are `SPREAD_DRAG_PROHIBITIVE`.
  Comparisons use exact Decimal values before formatting to 18 places.

## Files and evidence

- `internal/options/readiness_audit.go` and `readiness_audit_test.go`
  compose and test the matched evaluator and width frontier.
- `cmd/gelt-shadow-fleet/options_replay.go` dispatches the operation.
  `options_readiness.go` and `options_readiness_test.go` implement and
  exercise its private CLI. This specification is `docs/specs/FLEET-805.md`.

The invented QQQ fixture in TestOptionsReadinessCLI matched $0.20 of
natural spread against $50 of collateral (40 bps). The 2× stress added
$0.08 (56 bps total) and required $333.87 in equity. Repeated compiled
stdout and the 0600 receipt shared SHA-256
`04f3e5de81fe7afb8d0c4d0252308e1b179341188ed5751661b7e224f8d38bd1`.
The existing destination was preserved and strace recorded no network
calls. The synthetic multi-root cases exercised all three verdicts,
both option rights, all widths and the exact equity and drag boundaries.
