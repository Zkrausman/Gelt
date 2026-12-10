# Gelt

<p align="center">
  <img src="docs/assets/gelt-mark.png" alt="" width="72">
</p>

**Offline-first Go analysis and risk tooling, with a local options desk and a paper-only brokerage tier.**

**Status:** Active development · Linux-supported · V2 execution disabled.

Gelt works with supplied or synthetic inputs for option pricing, hypothetical spread payoff, portfolio-risk descriptions, and deterministic backtests. Its local web desk reads reports you select from disk. Missing quote/model values stay unavailable; malformed reports are rejected. The offline analytical path does not fetch market data or submit orders.

> **Scope:** The screenshots and JSON examples below are synthetic. They are not quotes, forecasts, recommendations, or evidence of profitability. Alpaca paper-only workflows are the authorized brokerage tier. Real-money operation and live endpoints are locked.

## The local options desk

The desk reads explicitly selected M29 enriched-chain, M30 spread-analysis, and M31 observation-journal JSON. The page labels the data as caller-supplied and unverified; it does not request credentials or contact a provider.

![Gelt options desk showing synthetic, caller-supplied option data and unavailable coverage](docs/assets/options-desk-desktop.png)

*Synthetic fixture, not live market data. The displayed unavailable values and stale-quote flag are intentional.*

<details>
<summary>Mobile layout (390 × 844)</summary>

![Responsive options desk showing the same synthetic fixture on mobile](docs/assets/options-desk-mobile.png)
</details>

## What is here

| Area | What it does | Boundary |
| --- | --- | --- |
| Go CLI | Supplied-CSV diagnostics/replays, option-chain enrichment, explicit spread analysis, and descriptive risk reports | Inputs remain caller-supplied; reports do not establish source authenticity, an edge, or trading readiness |
| Local options desk | Displays selected M29/M30/M31 reports, charts IV/Greeks and payoff, and shows coverage and unavailable reasons | Reads local files in the browser; it does not acquire quotes, select structures, recommend trades, or execute |
| Backtest and risk packages | Deterministic offline replay and descriptive risk calculations | Synthetic or supplied results are not paper/live performance evidence |
| Alpaca paper tier | Explicitly scoped paper-account and paper-order workflows | Exact HTTPS paper endpoint only; no live fallback; real-money/live endpoints remain locked |

The M29 → M30 → M31 flow is deliberately explicit: enrich one supplied chain, analyze only the structures in the supplied file, and optionally append an immutable observation. M30 does not discover, rank, or select candidate trades. M31 records an observation; it does not create a fill or alter the trade journal.

## Architecture

```mermaid
flowchart LR
  subgraph Offline[Offline and synthetic analysis]
    Data["Supplied CSV or JSON"] --> CLI["Go CLI · cmd/gelt"]
    CLI --> Pricing["pkg/pricing"]
    CLI --> Risk["pkg/risk"]
    CLI --> Replay["pkg/backtest"]
    Pricing --> Reports["M29/M30 JSON reports"]
    Risk --> Reports
    Replay --> Reports
    Reports --> Journal["Optional M31 observation journal"]
    Reports --> Desk["M32 local browser desk"]
  end
  Files["User-selected local report files"] --> Desk
  subgraph Paper["Separate Tier 2 paper-only boundary"]
    User["Explicit operator action"] --> Broker["pkg/broker paper clients"]
    Broker --> PaperAPI["Exact Alpaca paper endpoint"]
  end
  Live["Real-money / live endpoints: locked"]
```

The offline report path and the paper brokerage path are separate. `options-chain --enrich`, `scan-spreads`, and `shadow-cycle --dry-run` read local files and do not load credentials or use a provider. A separately requested options-chain lookup and paper workflows are outside this offline quickstart.

## Build and run the offline quickstart

### Requirements

- Linux is the supported development and delivery platform.
- Go 1.25.0 or newer; CI uses Go 1.26.11.
- Node.js 22 only if you want to run the V2 local web app.

Clone and build the CLI:

```bash
git clone https://github.com/Zkrausman/Gelt.git
cd Gelt
go build -o ./gelt ./cmd/gelt
./gelt help offline
```

Generate local reports from the synthetic example files. The as-of time, spot, and rate are explicit assumptions; nothing is fetched from a market-data service.

```bash
reports_dir="$(mktemp -d)"
./gelt options-chain --enrich docs/examples/options-chain.synthetic.json \
  --spot 100 --rate 0.03 --as-of 2026-12-07T15:00:00Z --max-quote-age 15m \
  > "$reports_dir/m29-enriched.json"
./gelt scan-spreads "$reports_dir/m29-enriched.json" \
  docs/examples/options-spread.synthetic.json \
  > "$reports_dir/m30-spreads.json"
printf 'Reports are in %s\n' "$reports_dir"
```

To view them, install the locked V2 packages and start the web workspace:

```bash
npm --prefix v2 ci --no-audit --no-fund
npm --prefix v2 run dev --workspace web
```

Open <http://127.0.0.1:3000/options-desk>, then choose the generated M29 and M30 files in the local file inputs. The desk runs in your browser and displays them as unverified supplied evidence. Stop the dev server with Ctrl+C. Remove the temporary report directory when you no longer need it.

### Optional observation journal

M31 accepts the M30 report plus an explicit status file:

```bash
./gelt shadow-cycle --dry-run "$reports_dir/m30-spreads.json" \
  docs/examples/shadow-status.synthetic.json
```

Despite the command's `--dry-run` flag, this appends one immutable observation to `~/.gelt/journals/shadow_journal.json`. It does not write the trade journal, create a simulated fill, or make a risk decision. The example statuses are explicitly `unavailable`; they are not current system status.

Command help describes the input limits and flags:

```bash
./gelt options-chain --help
./gelt scan-spreads --help
./gelt shadow-cycle --help
```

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

V2 CI uses Node.js 22 and also runs its tests, production build, smoke check, and sandboxed browser acceptance. See [AGENTS.md](AGENTS.md) for pinned tool versions and the complete delivery gates. Passing tests do not establish broker interoperability, real-market data quality, profitability, or operating readiness.

## Boundaries and status

- **Tier 1 — offline/synthetic:** supplied inputs, deterministic replay, option pricing, descriptive reports, and dry-run observation journaling.
- **Tier 2 — Alpaca paper-only:** explicitly authorized paper workflows. Paper clients must reject live or ambiguous endpoints.
- **Tier 3 — real money:** locked. No live account activation or real-money order path is authorized.

For M29 option enrichment, quote freshness and quality are checked before IV/Greeks are computed. Crossed, missing, illiquid, stale, or otherwise invalid quotes do not receive invented model values. M30 requires explicitly named hypothetical structures and reports incomplete coverage as unavailable. M31 records caller-supplied statuses without elevating them into current health or a decision. M32 computes no new market data; it presents selected report contents.

## Project guides

- [Developer onboarding](docs/ONBOARDING.md)
- [Go CLI reference](cmd/gelt/README.md)
- [V2 workspace guide and provenance](v2/README.md)
- [Dated project roadmap](docs/ROADMAP.md)
- [Project wiki](https://github.com/Zkrausman/Gelt/wiki)
- [Contributor guide](CONTRIBUTING.md)
- [M32 local options desk specification](docs/specs/M32-options-desk.md)
- [M33 offline pipeline regression](docs/specs/M33.md)
- [Agent guardrails](AGENTS.md)

## License

See [V2 license](v2/LICENSE) and the notices in [`v2/`](v2/).
