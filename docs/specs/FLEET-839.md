---
ticket: FLEET-839
issue: 689
base: a87e3a691ff99091ffc74697be1034ad0112fd9d
scope: Tier 1 synthetic five-session rehearsal
tier3_locked: true
route: ROUTE_SHADOW_ONLY
activation: false
---

# Five-session Paper drill

Run from the checkout root on Linux with trusted builds, cached modules,
zoneinfo, procfs, libseccomp, Landlock-capable setpriv and strace with
child tracing and syscall injection available. Use a fresh private bin
directory on an executable filesystem. All dates and quotes are synthetic.

```sh
bins=$(mktemp -d /tmp/gelt-build.XXXXXXXX)
GOPROXY=off GOFLAGS=-buildvcs=false GOMAXPROCS=2 GOTMPDIR="$HOME/.cache/gotmp" \
  go build -p 2 -o "$bins/" ./cmd/gelt-barbell-paper ./cmd/gelt-execsim
chmod 700 "$bins/gelt-barbell-paper" "$bins/gelt-execsim"
python3 -IS ops/paper/soak_drill.py --bin-dir "$bins"
```

The drill pins both executables, creates separate 0700 trees under a
disposable 0700 root and uses 0600 single-link regular files. Go children
receive fixed arguments, no credentials, a socket-denying filter and
Landlock restrictions. The only execution mode uses the in-process mock
RoundTripper. An empty environment stub and synthetic approval fixtures
exist only inside the drill. They grant no authority. A missing dependency,
unsafe path, unexpected receipt or gate mismatch exits 1 without a report.

## Independent tracks

| 2025 session | Adverse GLD path | Healthy GLD path |
| --- | --- | --- |
| June 26 | Enter 1 unit at $150 | Enter 1 |
| June 27 | Close a 0.25 partial, crash and replay | Buy 0.5 |
| June 30 | Rebalance to 1.5 | Sell 0.5 |
| July 1 | At 21:00 UTC, $275 cash plus 1.5 at $100 latches $425. NYSE closed | Buy 0.5 at the open |
| July 2 | At 13:30 UTC sell all 1.5 despite recovery to $500 | Sell 0.5 |

On June 27 strace interrupts the compiled publisher at its second renameat,
before the synced budget replaces the old one. Require SIGKILL, an intact
history prefix and digest, the new durable intent and a pending budget.
Every prior file except the appended intent log must retain its bytes,
including the unreleased buy claim. Reboot with the original terminal
lookup and post snapshot. Verify the exact pending ledger, confirmed cycle
and claim release. A second reconciliation must reproduce stdout and every
journal byte. Check deterministic client IDs, permanent markers, fills and
order outcomes throughout. The simulator retains the first latch after
flatten. Health still refuses at the recovered open.

Each $500 sleeve book sits inside a $100,000 synthetic account. Keep the
owner's 0.000207247 BTC in total and available units outside the strategy.
Check exact Decimal cash, cost basis, units, equity and zero ETF fees at
every step. Go consumes the original [published budget](FLEET-834.md).
Validate its prior close, remove only the two virtual summary fields in
the Python seed copy and append .0 to integer lot quantities. Record both
digests, the manifest digest and current marked balances. A stale $500
summary cannot hide the $425 open. Run preflight and healthcheck at fixture
time. Health uses copies of the original claims and the compiled per-order
drift audit after checking and projecting out the strategy and bar keys.

## Evidence and expected output

Each track independently runs the compiled soak KPI on its publisher's
Paper JSONL and safety history against $149.85 shadow fills with a $150
decision benchmark. All absolute drifts equal 10 bps. The compiled drag
simulator replays the same marks, targets, depth and clock with zero
spread and fees. Compare every tier's cash-equivalent equity, holdings and
breaker state. Generate the fixed [rehearsal](FLEET-829.md) with the compiled
planner and evaluate fresh synthetic readiness publications at July 3,
00:15 UTC. These are separate prerequisite exercises. Bind all four
actual reports in each [Packet #2](FLEET-835.md) manifest and compare the
unchanged CLI's JSON and Markdown with the reader.

Sample fields from the single stdout JSON report follow.

| Track | Orders | Duplicates | Accounting drift | Soak | Unsigned Packet #2 |
| --- | ---: | ---: | ---: | --- | --- |
| adverse | 4 | 0 | $0.00 | FAIL, partial_or_rejected | HOLD |
| healthy | 5 | 0 | $0.00 | PASS | PASS |

The adverse drag gate must report `drag_kpi_or_trip` with one actual trip
and a passing drift threshold. The unchanged packet soak gate also reports
`schema` because the failed KPI includes a reason. Preserve that report
byte for byte. Only the independent control passes. Neither packet
authorizes activation, spending, deployment or trading.

## Files and verification

- `ops/paper/soak_drill.py` runs and checks both chains.
- `ops/paper/test_soak_drill.py` exercises compiled replay, deterministic
  output, permission and link refusals, balance and BTC corruption, missed
  replay, lost latch, altered evidence and an 11 bps median.
- `docs/specs/FLEET-839.md` documents execution and evidence.

Run `python3 -m unittest discover -s ops/paper -p 'test_*.py' -v` and
`python3 scripts/diff_guard.py a87e3a691ff99091ffc74697be1034ad0112fd9d HEAD`.
The PR records the exact candidate, independent review and Linux checks.
