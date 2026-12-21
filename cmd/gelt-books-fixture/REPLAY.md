---
ticket: FLEET-514
scope: Linux offline BTC/USD replay
activation: false
---

# Manifest replay

From the checkout root, use a local JSON array or JSONL file.

```sh
go run ./cmd/gelt-books-fixture --manifest cmd/gelt-books-fixture/testdata/manifest.json --tape bars.jsonl --out first.json
go run ./cmd/gelt-books-fixture --manifest cmd/gelt-books-fixture/testdata/manifest.json --tape bars.jsonl --restart-at 1 --out second.json
cmp first.json second.json
```

Output goes to stdout by default. Output files must be new. The example
manifest pins the two synthetic-only intake packets and the BRK150 fixed
comparator. Packet paths resolve relative to the manifest. Use 1–64 unique
entries. Declare tape_origin as synthetic for generated fixtures. A caller
declaring native-local-offline-only must supply packets with matching rights.
This declaration proves neither provenance nor qualification. All backtest
PASS attestations are invented. The receipt binds the actual input bytes,
compiled digests, policies, transitions and final journal hashes.

Each BTC/USD row carries the completed bar end and first observation time
in RFC3339. Use decimal numbers or decimal strings. For example, these
are two invented hourly bars, insufficient for any example strategy.

```json
{"end":"2026-01-01T00:00:00Z","known_at":"2026-01-01T00:00:01Z","o":65000,"h":65100,"l":64950,"c":65050,"v":"1.01"}
{"end":"2026-01-01T01:00:00Z","known_at":"2026-01-01T01:00:00Z","o":65050,"h":65110,"l":65020,"c":65100,"v":"2.01"}
```

Cadence is 5m, 1h or 1d. The parser in pkg/shadow/replay_tape.go drops
observations later than end plus one minute and reports structured gaps
on stderr. Twelve consecutive five-minute bars supply an hourly close.
Only UTC midnight closes enter BRK150. Daily input cannot satisfy hourly
history. No indicator advances until its own contiguous history is present.
M36 retains the last qualified sample through gaps.

manifest_linux.go validates inputs before replay_linux.go provisions one
private FLEET-500 journal per strategy. Each can simulate one Paper action
per UTC day. In manifest order, qualified books reserve $20 against a shared
$90 ceiling. Each starts with $50 virtual and $50 simulated Paper capital.
The decision clock is end plus one minute. Synthetic fills model the known
close one second later for virtual and one minute later for simulated Paper.
They are assumptions, never observed executions. Fees round up at 25 bp
in USD except simulated Paper buys charged in BTC. USD uses millionths,
BTC uses billionths. Only the managed Paper lot can be sold, at least $10.
FLEET-501 risk breaches pause allocation and retain holds. Execution bounds
use the fixture pause control with a separate PauseCause. No broker is used.

Optional stop_at (manifest), pause_at (entry) and --restart-at take a
zero-based input row index before processing that row. Stop wins. Recovery
reopens the synced journals and reconstructs feature windows from the
immutable prefix. Temporary roots are deleted at exit. This exercises
bar-boundary recovery within one CLI run.

Run go test ./pkg/shadow ./cmd/gelt-books-fixture -run 'Manifest|Replay'
for the generated OHLCV fixtures, CLI byte comparisons, restart, lock,
gap, competition, Stop and pause checks in replay_tape_test.go and
manifest_linux_test.go. main_linux.go retains the prior fixture modes.
