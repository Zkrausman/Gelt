# Factory discovery run 1

**Historical screen blocked. Zero candidates scored and zero manifests emitted.**
No historical performance, venue concordance, throughput or qualification
can be inferred. The CLI returned `NOT_QUALIFIED` with
`PREPARTITIONED_TRAIN_VAL_REQUIRED` before opening a candle object.

## Preregistered screen

The fixed family uses the [FLEET-638 rule definitions](../specs/FLEET-638.md).
All three daily packets have a 20-bar window, 100 bps volatility target,
14-bar ATR and 30000 bps trailing multiplier. Reversions use a 20000 bps
band multiplier. Rotation takes two positive leaders. These are hypotheses,
with no claim of prior empirical support.

| Hypothesis | Canonical packet SHA-256 |
|---|---|
| BTC Bollinger reversion | `e061d11bd6b934c9877127fada2b8ea429c700a8c7da06041648e0c124b9dbee` |
| ETH Keltner reversion | `5523809f2c3c27998f07d53ace4a006b67f7cd0273a60264319dce41c5865042` |
| Six-symbol momentum rotation | `6d5ee366c9ec3fff133ff3f9fb25b7eec8493d9e5c69a3eb74cd7e6bd420e3bf` |

Family SHA-256 `9e691b67e9d4337340f72208403ecdb0f3864b418069cf8f7a39a7647e847931`
was computed before the historical CLI invocation. The refusal occurred
at metadata validation, so no experiment or holdout consumption was recorded.

## Historical evidence on 2026-12-22 UTC

Verified SHA-256 of each canonical manifest payload in the existing local
caches. The last column hashes the canonical map from every series key to
its declared object SHA-256. This pins the declarations only. No original
object bytes were opened or independently rehashed in this run.

| Catalog | Payload SHA-256 | Declared object map SHA-256 |
|---|---|---|
| Coinbase Exchange | `84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761` | `4895b4b943c805f59a9b2d55837d2f1afe3e935eae1748ebe7824a358d97e203` |
| Alpaca US | `28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7` | `8fbeaddd82b6951bc39279cde415c46ca98f6dc915027048ce817ff607906ebb` |

The two Coinbase copies agree. Each cache catalog declares 12 whole-series
objects. The [frozen daily window](../specs/FLEET-635.md) spans 1,909 days.
The required projection contains 1,145 training days starting 2021-09-30
and 382 validation days starting 2024-11-18. It must end **before**
2025-12-05 UTC. The following 382 days through 2026-12-22 exclusive stay
sealed. Neither cache supplies a separately pinned projection. The Alpaca
catalog also has incomplete history. An aligned, independently pinned overlap
projection and complete active-roster validation returns are missing.

One invocation with sockets disabled and an audit hook refusing market-cache
opens other than manifest metadata took 0.165 s wall time and exited 2.
This measures refusal latency. No tuning, retries or data requests followed.

```sh
python3 -m research.factory run --lake "$CB" \
  --manifest-sha256 84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761 \
  --alpaca-overlap-lake "$ALP" --ledger "$d/history/ledger.jsonl" \
  --out-manifests "$d/history/inactive"
```

Here `CB` and `ALP` were the existing Coinbase and Alpaca cache roots.
The output paths were in a temporary directory. Neither the ledger nor the
manifest destination was created.

## Separate synthetic timing

This timing predates the v5.1 cash-start correction at PR #439. It is
historical evidence for the earlier implementation only. The synthetic
benchmark and historical invocation were not repeated.

The CLI processed the same three packets against two temporary,
explicitly synthetic six-symbol projections. The fixture builder in
`research/factory/test_factory.py` used 1,000 logical days, with only 600
training and 200 validation rows written per symbol. The second venue's
phase shift was 13. No holdout rows were generated. On Python 3.14.4,
the end-to-end elapsed time was **1.386 s for three candidates, 2.16
candidates/s**, including startup, both venues, three stress levels and
2,000 joint bootstrap draws. All three failed stressed expectancy and
concordance. Roster correlation was unavailable. No manifest was emitted.

- Synthetic CLI result SHA-256 `88be675250dde3add8e9672ef731a5ddbdfe208687fc4176379c39725f69bd5b`
- Synthetic experiment ledger SHA-256 `fca9fd7e2ab6233d6dd1f51a3770139da494f023a51b62753c1f14702cb38641`

## Qualification remains unavailable

At `9d9d672`, [Qualify](../../pkg/backtest/qualification.go) requires the
[native registry](../../pkg/rules/compiler.go) with the v1 BTC/USD hourly
profile and a native tape. The existing Python v4 statistics are screening
tools. The v5.1 compiler and simulated registry do not supply a compatible
single-shot qualifier. A separately scoped implementation would need to
bind the entire preregistration and sealed data identity to a durable,
one-use qualification receipt. No qualification, hot reload or activation
occurred.
