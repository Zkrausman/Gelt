---
ticket: FLEET-669
base: 85017c463701f6ff2599d6b458f23a4014a4ab91
scope: offline daily shadow candidates and CLI regression
tier3_locked: true
reserved_btc: "0.000207247"
paid_usd_per_month: "0.00"
activation: false
---

# Daily 55/20 shadow candidates

The two new files in `cmd/gelt-shadow-fleet/manifests/candidates/` use
the existing daily v4 `channel` vote. A flat book enters when the close
strictly exceeds the previous 55 highs. A long book exits below the lowest
of the previous 20 lows. Equality preserves the latch. The spine applies
day D's decision at the D+2 open. Each book has its own simulated $10,000.
The symmetric fee is 25 bp plus 5 bp slip each way. Relative to 15/25 bp
fees, entry costs 10 bp more before slip and the exit fee matches.

FLEET-667 used close extrema, a shared winner across BTC and ETH and
next-open execution. These independent high/low books can both hold at once.
The retrospective Train+Val returns cannot be attributed to these candidates.
No qualification, funding or activation follows from this change.

`cmd/gelt-shadow-fleet/candidates_test.go` runs the actual CLI through
`-mode live-forward -spine` with 70 invented UTC frames and disposable state.
The rolling boundaries force entry and exit at zero-based opens 58 and 62.
The test checks exact quantities, fees, cash, basis and equity before and
after fills and at the end, plus locked shadow routes and the BTC reserve.
Run `go test -p 2 -v ./cmd/gelt-shadow-fleet/...` under the shared Go lock.
The package passed normally (19.177s) and with the race detector (51.757s).
Package vet, build and lint passed. A disposable directory drill verified
the pins, swap and restoration with repository templates. No manager or
collector job ran in the drill.

## Owner-only handoff after separate approval

No command below was run on the host. First verify the reviewed revision,
binary, unchanged FLEET-661 units, private link-free directories, exclusive
writer, free space, six-product coverage and public data authorization under
the [daily runbook](../runbooks/autonomous-fleet-ops.md#daily-public-shadow-clock-fleet-546-and-fleet-661).
Follow its owner rollback stop sequence. Verify all four units inactive,
no queued jobs or automatic restarts and no open writer. Snapshot the
quiescent tree and record the old cursor and hashes. Never hot-replace
manifests in an existing registry, which is add-only.

After 00:05 UTC, in Bash from the approved checkout, stage on the same
filesystem. Choose a day with time to finish before the next UTC midnight.
The first collection must contain exactly 55 completed days for warmup.

```bash
set -euo pipefail
umask 077
root="$HOME/.local/state/gelt-shadow"
stage=$(mktemp -d "$root/.candidate-669.XXXXXXXX")
printf 'Record staging path %s\n' "$stage"
mkdir -m 700 "$stage"/{old,manifests,tape,state}
install -m 600 cmd/gelt-shadow-fleet/manifests/candidates/{btc,eth}-donchian-55-20.json "$stage/manifests/"
(cd "$stage/manifests" && sha256sum -c - <<'PINS'
194664fe7043e91f09e30766fd644ae5d0272f0286cd0db1d3b8424dbae893af  btc-donchian-55-20.json
a3d0be3ab65f0c3ef3626c206d87cd297fc49f776b34336dc218e79606faad69  eth-donchian-55-20.json
PINS
)
date -u -d '55 days ago' +%FT00:00:00Z >"$stage/start.utc"
python3 -IS ops/fleet/healthcheck.py --templates "$root/units"
```

Review the staging path, date and both pins. With the clock still stopped,
swap these four entries only in the same shell. Each rename is separate.
On interruption hold everything stopped and reconcile each saved entry
before proceeding. Keep the binary and linked units in place.

```bash
for item in manifests tape state start.utc; do
  mv -T "$root/$item" "$stage/old/$item"
  mv -T "$stage/$item" "$root/$item"
done
```

After explicit owner approval for public collection and the first shadow
tick, request the one-shot job. Its success queues the forward job.

```bash
systemctl --user start gelt-shadow-collect.service
```

Wait for both jobs to finish and verify fresh successful timestamps.

```bash
systemctl --user show -p Result -p ExecMainStatus -p ExecMainExitTimestamp gelt-shadow-{collect,forward}.service
python3 -IS ops/fleet/healthcheck.py --shadow-root "$root"
```

Require exactly btc-donchian-55-20 and eth-donchian-55-20, both flat at
55 bars, conserved balances, tier3 locked, ROUTE_SHADOW_ONLY, no allocation,
the full BTC floor and no paid calls. If the owner accepts this baseline,
record its UTC close and separately authorize scheduling.

```bash
systemctl --user start gelt-shadow-collect.timer gelt-shadow-cobalt.service
```

Count only the next 7–14 distinct consecutive healthy daily closes. Exclude
warmup and duplicate catch-up ticks. This window may yield zero trades.
Stop and investigate gaps, stale data, drift or failed checks. The tape is
finite (3,650 frames maximum). No automatic promotion or Paper permission.

For a completed swap, repeat the runbook stop and quiescence checks.
After owner approval, preserve the candidate generation and restore the
paired original entries using the recorded staging path and root.

```bash
mkdir -m 700 "$stage/retired"
for item in manifests tape state start.utc; do
  mv -T "$root/$item" "$stage/retired/$item"
  mv -T "$stage/old/$item" "$root/$item"
done
```

Verify the saved hashes and cursor before any separate restart decision.

## Macro-6 follow-up

First verify that a free, unauthenticated IEX source is available and
permitted. Otherwise keep this blocked. A future collector would need
completed, aligned SPY, QQQ, SMH, TLT, GLD and XLE sessions, a pinned
exchange calendar, adjustment provenance and explicit missing-session
refusal. Warm 120 sessions, rank eligible funds every fifth session against
cash, retain SPY as benchmark and simulate the next eligible open in a
separate ETF book. No ETF feed or executor is included.
