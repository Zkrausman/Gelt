---
ticket: FLEET-829
issue: 670
base: 880aa1174c9b88c815062c0c59a2835f24389d88
scope: Offline synthetic Stage 2 rehearsal
tier3_locked: true
activation: false
---

# Rehearse a $500 sleeve in a $99,999.75 account

Run from the checkout root on Linux. Use a new private directory for the report.

```sh
out=$(mktemp -d)
python3 -BES ops/paper/rehearse_100k.py --output-dir "$out"
cat "$out/rehearsal-summary.json"
```

The default `python_only` mode runs the existing preflight and health gates with
synthetic plans and journal evidence. It requires no Go build. To additionally
check the planner, supply a trusted local executable.

```sh
python3 -BES ops/paper/rehearse_100k.py --output-dir "$out" --bin ./gelt-barbell-paper
```

The `external_dry_run` label records that an executable ran. The caller must
verify its provenance. The command pins one regular executable owned by the
caller or root, rejects final symlinks and group or world writable binaries,
and invokes only `--dry-run=true --forward receipt.json --snapshot snapshot.json`
with `--sleeve-budget sleeve-budget.json` for the first two cases. Only
GOMAXPROCS is passed in the environment. The planner must return the
expected canonical plan, including IDs, timing, balances and intents, or
the specific missing-ledger refusal. No fetch or execution mode is used.

External mode requires Linux Landlock, libseccomp.so.2 and a version of
`/usr/bin/setpriv` with Landlock and seccomp filter support (tested with
util-linux 2.41.3). The child receives read-only access to the synthetic
planning inputs and runtime dependencies. Socket creation, connections and
io_uring setup terminate the child. The command fails if the restrictions
cannot be applied. No settings or policies are installed on the host.

All inputs are generated inside a temporary 0700 tree with 0600 files and a
fixed synthetic UTC clock. The empty env stub is checked by metadata. The
fixture approval marker cannot authorize an actual session. The CLI accepts
no account path, state directory, approval file or credentials.

The output directory defaults to the working directory and must be owned by
the operator with mode 0700. Use `--output-dir` when the checkout is shared.
Success atomically replaces `rehearsal-summary.json` with a synced 0600 file
and prints the Markdown table. Existing symlinks, hard links and wrong modes
are refused. A failed check exits nonzero. Never treat a previous summary
as evidence of a successful rerun.

## Expected Python-only output

| Scenario | Account USD | Sleeve USD | Preflight | Health |
|---|---:|---:|---|---|
| healthy | 99999.75 | 500.00 | READY | HEALTHY |
| loss | 99924.74 | 424.99 | BREAKER | BREAKER |
| missing_budget | 99999.75 | n/a | SLEEVE_REQUIRED | SLEEVE_REQUIRED |

The healthy plan assigns $225 each to GLD and BTC/USD and preserves $50
cash. The owner’s 0.000207247 BTC is excluded from the sleeve throughout.
The loss case follows the [FLEET-819 fixtures](FLEET-819.md). A $200 GLD
position falls to $125.49 and a $0.50 base-asset fee leaves $199.50 of BTC.
With $100 cash the sleeve holds $424.99, a $75.01 loss that trips the $425
breaker. After the NYSE close the expected GLD exit is deferred and the BTC
exit is limited to 0.001995000 BTC. No sale proceeds fund another claim.

A paired control restores GLD to $200 at the same off-hours clock. The
$499.50 sleeve clears preflight. Health must pass with the synthetic latch
clear and refuse with BREAKER when it is set. This isolates health's latch
check from the equity trigger. Dry-run planning does not write or exercise
the Go execution journal's persistent latch. The missing-budget case omits
both the ledger and its manifest hash and requires refusal by both gates.

## Files and verification

- `ops/paper/rehearse_100k.py` generates the packets, runs the gates and publishes the summary.
- `ops/paper/test_rehearse_100k.py` tests exact conservation, file guards, isolation, plan mismatches, atomic publication and repeatability.
- `docs/specs/FLEET-829.md` records usage, expected results and verification scope.

All eight new tests and 26 compatible existing Ops tests passed. The existing
`test_capped_core_replay_to_healthcheck` was excluded because it builds Go
and exercises a mock submission. No compiled planner was used in this run.
The external interface was tested with an isolated Python executable double.
Linux strace on both final modes observed zero socket calls and only exclusive
write-only creation of empty env stubs beneath the disposable rehearsal root.


The independent review of `85ae685` identified missing child isolation.
A synthetic outside-file read and an intercepted socket attempt reproduced
the gap. The correction adds the process restrictions and negative tests
for file reads, writes and socket creation. No second review was run.
