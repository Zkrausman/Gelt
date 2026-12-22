---
ticket: FLEET-641
title: Offline researcher handoff
base: e3c59e84e04305cc6aee8fec841385b20297a3f5
status: NOT_QUALIFIED
activation: false
---

## Scope

One operator-initiated batch of 3–8 economic hypotheses feeds the
[FLEET-639 screen](FLEET-639.md). A researcher receives a small, sanitized
brief. Only the trusted factory reads pinned Train + Validation objects.
There is no scheduler, model invocation, agent tool access, paid call,
broker, manifest publication or promotion path.

The historical lake still lacks a separately pinned Train + Validation
projection. The native single-shot qualifier still accepts only the older
BTC/USD hourly profile. [Run 1](../research/factory-discovery-run1.md)
documents both gaps. This interface does not supply venue overlap evidence.
A screen cannot establish qualification, even when it exits successfully.

## Files and entry points

- `research/agent_discover/__init__.py` defines the package boundary.
- `research/agent_discover/researcher.py` validates the evidence, builds
  the brief, generates the fixed local baseline and checks responses.
- `research/agent_discover/__main__.py` reserves the campaign and invokes
  the actual factory argument parser and runner with `--proposals`.
- `research/agent_discover/test_discover.py` uses temporary synthetic
  projections, a mock researcher response and a disposable home.
- `docs/specs/FLEET-641.md` records the contract and evidence.

Run from the checkout root. The following example assumes an isolated
fixture home and an already provisioned private campaign directory. Keep
the same home and state across all attempts. Never point it at a manifest
inbox. No ordinary user state was used for verification.

```bash
inputs=(--lake "$TRAIN_VAL" --manifest-sha256 "$PROJECTION_PIN"
        --evidence "$SANITIZED" --evidence-sha256 "$EVIDENCE_PIN")
python3 -m research.agent_discover brief "${inputs[@]}"
python3 -m research.agent_discover run "${inputs[@]}" \
  --state "$HOME/.local/state/gelt/agent_discover" --local
```

The second command selects three fixed grammar hypotheses. It uses
topic-matched corpus references and sets the volatility target to 125, 100
or 75 bps for low, normal or high volatility respectively. These choices
are illustrative and have no empirical performance claim. The local
baseline needs all six symbols and both momentum and reversion references.

## Custodian input and researcher interface

Supply the FLEET-639 projection payload pin. The second SHA-256 covers the
exact bytes of a separate, operator-approved JSON sidecar of at most
32 KiB. It must contain only these fields.

| Field | Value |
|---|---|
| `schema` | `gelt.train-val-diagnostics.v1` |
| `projection` | Same projection payload pin |
| `start`, `validation`, `end` | Exact UTC seconds from that projection, end exclusive |
| `regime` | `range`, `trend` or `mixed` |
| `volatility` | `low`, `normal` or `high` |
| `corpus` | 1–32 unique records containing only `canonical_url` (modern arXiv abstract URL) and `topic` (reversion, momentum, trend or risk) |
| `paper2agent_sha256` | Lowercase SHA-256 of reviewed numerical reference evidence |

The custodian must check the [corpus](../../research/corpus/) and
[Paper2Agent](../../research/paper2agent/README.md) sources and derive the
two categories solely from Train + Validation. A pin binds the supplied
bytes. It cannot establish that an external author classified them
correctly or that a paper supports a hypothesis. The numerical reference
is context for risk analysis only. No source files, paper prose, private
paths, dates, holdout metadata or candles go to the researcher.

For an alternative zero-paid-API author, give only the canonical stdout
of `brief` to an isolated offline author. The adapter boundary is a file,
with no plugin imports, command flags or subprocess execution. Use
`--response FILE` in place of `--local` for the one run. Supply a JSON
object of at most 256 KiB containing exactly `brief_sha256` (SHA-256 of the
brief including its LF) and `proposals` (array). Each entry requires a
complete v5 or v5.1 `packet`, a printable economic `rationale` of 20–1024
characters and at least four words, and 1–8 distinct `citations` from
the brief including a corpus reference. Human review of the economics
remains necessary. Use optional `requires` for up to eight unavailable
primitive names with a valid base packet. The factory records these in
`missing_primitives.jsonl` and counts them in the trial total without
executing the base packet. Invalid packets and duplicate normalized rules
are rejected before reservation.

## Persistence and failure behavior

The fixed directory must already belong to the operator, have mode 0700,
be empty on first use and be outside the projection. A nonblocking directory
lock serializes writers. The first write reserves the campaign. Exclusive
creation and fsync preserve `proposals.jsonl` and `registration.json` with
the brief, batch, family, projection and holdout hashes before the factory
writes its own hash-linked `factory.jsonl` registration and reads bars.
The ledger remains in that directory. The factory's unused destination
`inactive` must stay absent. Partial state, an interrupted attempt, changed
proposals or another output path cannot authorize a retry. Replacing the
home or erasing history would defeat this local guarantee. Preserve these
files and stop for independent reconciliation after interruption.

Exit 0 means a brief was produced or a retrospective screen ran. Exit 2
means blocked or unscored. Results stay `NOT_QUALIFIED` with zero emissions.

## Evidence

With sockets disabled, `python3 -m unittest discover -s research/agent_discover`
passed 12 tests on Python 3.14.4 and 3.12.14. The factory suite passed 17
tests. The module CLI ran on a temporary six-symbol synthetic projection
with 120 training and 40 validation days. Three proposals registered and
screened. The repeat invocation exited 2. No historical scoring occurred.

| Synthetic receipt | SHA-256 |
|---|---|
| Brief | `91a02a58fc244389236c622d890349374593fae6da55759ddb7294fae1daff99` |
| Proposals | `b4e2054de50d74584b3b5268b809552768142284e4facd0132c69efcb6126609` |
| Registration | `b985600fb623f63bf83acccfc24af1b5146cabb2096203d99c9dee165cd73f86` |
| Factory ledger | `388bd5435737c86b8084c159f9a750739500979b23b6ef3692404ead93d0fc01` |
