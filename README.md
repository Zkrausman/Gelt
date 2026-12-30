# Gelt

<p align="center">
  <img src="docs/assets/gelt-mark.png" alt="" width="72">
</p>

**Offline analysis, deterministic backtests and risk tooling.** Linux is the
supported development platform. Broker workflows require separate authorization.
Live accounts and real-money orders remain locked. Paper clients must use
the exact Alpaca paper endpoint and reject live or ambiguous endpoints.

## Run an offline example

From the repository root, run the drawdown tests with the Python standard
library. See the [research CI job](.github/workflows/ci.yml) for the interpreter pin.

```sh
python3 -B -m unittest -v research.stats.test_drawdown_episodes
```

Look for `test_recovered_then_open`. In this [synthetic example](research/stats/test_drawdown_episodes.py),
the series returns to its previous high, then falls again. The
[episode tracker](research/stats/drawdown_episodes.py) records the observation
where the first decline recovered and leaves the next recovery as `None`.
Indices count observations, so the example makes no assumption about elapsed days.

Run the broader statistics checks with `python3 -B -m unittest discover -s research/stats -v`.
Neither command needs an account, quotes or a running service. These fixtures
provide no evidence of profitability or trading readiness.

## Explore the Go packages

| Package | Scope |
| --- | --- |
| [Pricing](pkg/pricing/pricing.go) | European option model with supplied inputs |
| [Portfolio risk](pkg/risk/README.md) | Descriptive aggregation of supplied positions |
| [Backtests](pkg/backtest/engine.go) | Offline simulation |

See [go.mod](go.mod) for the minimum Go version and [CI](.github/workflows/ci.yml)
for the toolchain pin. Go checks require the module dependencies.

## Historical options desk example

The screenshots illustrate [synthetic inputs](docs/examples/). The
`cmd/gelt` CLI and `v2` web workspace are absent from this tree. The example
shows how unavailable values were presented and does not require a local server.
These fixtures are neither recommendations nor evidence of live prices.

![Gelt options desk showing synthetic, caller-supplied option data and unavailable coverage](docs/assets/options-desk-desktop.png)

*Synthetic fixture, not live market data. The displayed unavailable values and stale-quote flag are intentional.*

<details>
<summary>Mobile layout (390 × 844)</summary>

![Responsive options desk showing the same synthetic fixture on mobile](docs/assets/options-desk-mobile.png)
</details>

## Verification

The standard Linux Go checks are:

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
golangci-lint run
govulncheck ./...
```

See [AGENTS.md](AGENTS.md) for pinned tool versions and the complete delivery gates. Passing tests do not establish broker interoperability, real-market data quality, profitability, or operating readiness.

## Boundaries and status

- **Tier 1 — offline/synthetic:** supplied inputs, deterministic replay, option pricing, descriptive reports, and dry-run observation journaling.
- **Tier 2 — Alpaca paper-only:** explicitly authorized paper workflows. Paper clients must reject live or ambiguous endpoints.
- **Tier 3 — real money:** locked. No live account activation or real-money order path is authorized.

The [observation journal](pkg/shadow/observation_journal.go) can persist records
even when no order is placed. The offline statistics example above does not
invoke the journal or any broker client.

## Project guides

- [Developer onboarding](docs/ONBOARDING.md)
- [Dated project roadmap](docs/ROADMAP.md)
- [Project wiki](https://github.com/Zkrausman/Gelt/wiki)
- [Contributor guide](CONTRIBUTING.md)
- [Agent guardrails](AGENTS.md)

## License

The original V2 license reference was `v2/LICENSE`. This tree omits the V2 workspace and its notices.
