---
ticket: FLEET-523
scope: offline BTC daily signal transfers
activation: false
---

# Frozen comparison

Use only the two cited envelopes in research/intake/packets. Compile their
closed packet fields with FLEET-522. Apply its EMA seed, equality and event
semantics with a fresh 152-day prefix per FLEET-519 fold. Compare EMA 6/95
and SMA 7/21 to hold, daily BRK150 and SMA20/100 at both original costs,
all five years and combined. ETH controls only. No window selection.
No native qualification or ranking. The historical benchmark was already
known. This is retrospective, including overlap with paper development.

## Reproduction

From the root with cached modules, local Go 1.26 and Python 3.11+, set
CACHE to the private #337 cache directory and OUT to a fresh private path
outside Git. Never publish raw bars, curves or private exports.

```sh
export GOFLAGS=-p=2 GOMAXPROCS=2
flock /tmp/zack-gelt-heavy-tests.lock python3 -IBS research/intake/paper_daily.py "$CACHE" "$OUT"
flock /tmp/zack-gelt-heavy-tests.lock python3 -IBS research/intake/test_paper_daily.py
```

The cited envelopes carry the unchanged closed v2 object in `packet`.
`research/intake/paper_daily.py` verifies their byte pins and #336
provenance, loads the original SHA-pinned cache and sends only BTC folds
to `research/intake/daily/main.go` for CompileDaily and ReplayDaily.
Every target and event must agree with independent rational MA arithmetic.
Every opening and final balance must match benchmark519.trade. Control
paths and regime labels come from benchmark519.fold. The private
`daily-transfer/v1` leaderboard.json uses benchmark519.summarize, omits
curves and requires a complete 96-row matrix with null ranks. It is
deliberately separate from the viewer format that ranks every scored row.

traces.jsonl uses a separate closed public-daily-transfer-v2 validator.
The FLEET-517 check compares underlying BTC, cadence and longest MA window.
The source venue is preserved separately. A window is not warm-up length.
No dated direction, regime sign, turnover limit or drawdown ceiling was
asserted. Both checks remain UNVERIFIABLE. A signal match cannot establish
a paper's returns or confer training rights. test_paper_daily.py covers
invented bars, precision, lag, ETH rejection and invalid trace/board rows.
See docs/research/paper-sweep-gap-report.md for the comparison.

## Remaining contracts

FLEET-513 expects a FLEET-511 evidence envelope and the hourly v1 registry.
A native path requires v2 evidence validation and dispatch, accepted config
identity, a frozen daily qualification plan, rights and availability
evidence, daily controls and a FLEET-499 daily tape and scoring contract.
An ETH paper run additionally needs an ETH compiler/replay profile and an
explicit cross-asset hypothesis. Neither BTC paper establishes one.

## Evidence

The private run checked 7,260 daily decisions across both costs and both
transfers. All 72 control summaries including regime results matched #337.
The FLEET-513 batch entry point returned invalid_packet for each input,
with no FLEET-499 result. The public copy of the two trace rows is
research/intake/paper-daily.jsonl. SHA-256 receipts follow.

- leaderboard.json `23555bed8e976d7011e2ad3238cf0cf2bfe90b885744941462abfe0da49aaacc`
- traces.jsonl `0b2e3655f4f16d2f81162fb7b5d70d161a8eb29cd2431b75945071fce07b0ffb`
