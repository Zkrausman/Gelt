---
ticket: FLEET-571
base: b3b9091e0c2a9069e165881987d9887037331b8b
scope: offline read-only operator commands
activation: false
---

# Offline fleet operator

Run from the checkout root with trusted, immutable local inputs. These
commands grant no owner approval, trading authority or access to a service.
`cmd/gelt-shadow-fleet/main.go` routes any explicit `-op` before legacy flag
parsing, even after a positional argument or `--`. Legacy replay, spine and
live-forward remain separate. Operator invocations reject `-mode`, `-state`,
`-spine`, `-spine-summary`, unknown flags and extra arguments.

## Replay status and invariants

```sh
fixture=test/shadow_e2e/testdata
pin=52aec2744b74dc5849afe172c261b50d33fcbc2dd616689151a0eea3325cd36f
for op in status verify-invariants; do
  go run ./cmd/gelt-shadow-fleet -op "$op" --json \
    -tape "$fixture/bars.json" -sha256 "$pin" -manifests "$fixture/manifests"
done
```

`cmd/gelt-shadow-fleet/operator.go` runs `wiring.Replay` on the pinned
paired tape and two explicit manifests. Only the tape is hashed against
the supplied pin. Each call uses a fresh temporary workspace for the
replay database and reports, removed before output. No existing fleet
state is opened. Without `--json` the two views use indented JSON.

- `status` returns the same in-process Cobalt snapshot as spine. The
  fixture has two `REPLAY` rows, each with equity `"11408.00"`, and
  `Lifecycle.tier3_locked` is true.
- `verify-invariants` emits the spine summary only after replay integrity
  and book reconciliation succeed. Sample fields include
  `"schema":"gelt.synthetic.spine.v1"` and `"last_bar":"2025-01-20T00:00:00Z"`.
  A pin mismatch exits nonzero with no report.

## Digest and dossier

```sh
dir=$(mktemp -d)
printf '%s\n' '{"table":"fills","bar_ts":"2025-01-01T00:00:00Z"}' > "$dir/store.jsonl"
go run ./cmd/gelt-shadow-fleet -op digest --json -period daily \
  -as-of 2025-01-01T00:00:00Z -store "$dir/store.jsonl"
printf '{}\n' > "$dir/manifest.json"
go run ./cmd/gelt-shadow-fleet -op dossier --json -dir "$dir" \
  -sha256 ca3d163bab055381827226140568f3bef7eaac187cebd76878e0b63e9e442356
```

`lifecycle.Digest` takes `daily` or `weekly`, an RFC3339 clock and at least
one explicit `-fleet`, `-lifecycle`, `-store` or `-research` export.
The example returns `"fills":1` and `"shadowfleet":{"status":"unavailable"}`.
See [digest inputs](FLEET-567.md).

`backtest.ReadDossier` checks the [pinned dossier](FLEET-570.md).
The example deliberately pins an empty JSON object. It returns
`"status":"FAIL"` and exits 1 for invalid provenance. Missing evidence
also exits 1. A passing dossier only reports offline checks. Both
operations print Markdown without `--json`.

## Verification

`cmd/gelt-shadow-fleet/operator_test.go` invokes the command in child
processes for all four operations, checks JSON, cleanup and exit codes,
and exercises mixed legacy, mutation and owner-gate refusals.
Run `go test -p 2 -count=1 ./cmd/gelt-shadow-fleet/... ./test/archcheck/...`.
The graph retains eight command directories, 35/47 reachable packages,
12 existing islands and zero new islands.
