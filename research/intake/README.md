---
ticket: FLEET-513
scope: offline research intake and optional RSS leads
profile: crypto-rules/v1
---

# Run an offline batch

From the Gelt root with Linux, Python 3.11+, local Go 1.26 and the existing
module cache, choose a fresh output directory. No dependency downloads are
needed. Serialize builds and tests with the shared heavy-test lock.

```sh
flock /tmp/zack-gelt-heavy-tests.lock env GOFLAGS=-p=2 GOMAXPROCS=2 \
  python3 -I -S -B research/intake/batch.py \
  research/intake/momentum.json research/intake/roc.json pkg/rules/testdata/btc-native.json \
  --plan research/intake/fixture/plan.json b6fb0e53b9227d094315a62e678a5025db614aa958e66ec8d9fbaf49b7f4d852 \
  --fixture-tape research/intake/fixture/tape.json 70549872302c4db19113e9e5708443e725bf9858b7248897e08247876f62737b \
  --out /tmp/gelt-intake-example
```

The two [FLEET-511](../../docs/specs/FLEET-511.md) examples are synthetic-only.
The third exercises a native **input format** with 27 invented hourly bars.
The fixture imitating that format is deliberately labeled invented-fixture.
It tests two scored bars with 25 bps fees and 5 bps adverse prices. A fixture
PASS remains NOT_PROVED with no rank. Never use this tape as native evidence.

## Inputs and evidence

- `batch.py` reuses emit.validate. Supply approved local files only, without
  secrets. Source annotations are evidence, never executable instructions.
  Each packet and plan is limited to 1 MiB. Depth is limited to 48.
  `compile/main.go` passes the validated packets through one rules.Registry
  in argument order. First accepted revision wins. Repeats score only once.
- For authorized offline native data only, use `--authorized-tape FILE SHA256`
  (16 MiB maximum). Repeat `--plan FILE SHA256` for distinct compiler digests
  on the same tape. Supply independently frozen pins covering exact bytes.
  Source, rights, history and comparable fold/capital assumptions are caller
  attestations. See [FLEET-499](../../docs/specs/FLEET-499.md). The existing
  gelt-qualify executable receives copies of those bytes with tape on stdin.
- `candidates.json` and `candidates.md` contain the same rows. Check each
  status even on successful batch exit. Only scored native PASS rows rank,
  by descending total net model P&L across folds in 1e-8 USD, then ascending
  strategy ID, revision and compiler SHA. Independent folds start flat.
  Partial scores on NOT_PROVED carry no rank. No profitability claim,
  promotion, execution or spending authority follows.
- Only explicit `--feed q-fin.TR` or `--feed q-fin.ST` enables public arXiv
  RSS metadata. `feeds.py` locks `~/.cache/gelt-research/arxiv.next` and
  records the next allowed request time across invocations for the same
  user. A busy lock skips the feed safely. It uses one connection at
  a time with at least three seconds between reads, 12 seconds per request,
  three attempts within 36 seconds per feed, and at most 500 items in 1 MiB.
  Retry-After applies across both feeds on the same host. A delay outside
  the budget skips the request. No link traversal, credentials, model calls
  or metadata-to-packet conversion. Extractor defines a future interface only.

## Offline verification

```sh
flock /tmp/zack-gelt-heavy-tests.lock env GOFLAGS=-p=2 GOMAXPROCS=2 \
  python3 -I -S -B research/intake/test_batch.py -v
```

`test_batch.py` runs the real compiler and qualifier twice, checks identical
report bytes, pin failures, conflicting revisions, missing evidence, malformed
inputs, ranking ties and bounded RSS behavior using loopback and stubs only.
