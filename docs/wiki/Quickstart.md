# Quickstart

## Requirements

- Linux for supported development and delivery.
- Go 1.25.0 or newer (CI uses Go 1.26.11).
- Node.js 22 for the local V2 web workspace.

## Build the CLI

```bash
git clone https://github.com/Zkrausman/Gelt.git
cd Gelt
go build -o ./gelt ./cmd/gelt
./gelt help offline
```

## Run synthetic M29 and M30 reports

The checked-in JSON inputs are fictional. Spot, rate, and analysis time are
explicit assumptions; these commands do not request market data.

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

## Open the local options desk

```bash
npm --prefix v2 ci --no-audit --no-fund
npm --prefix v2 run dev --workspace web
```

Open <http://127.0.0.1:3000/options-desk>, then select the generated M29/M30
reports. The desk reads files locally in the browser and presents their values
as unverified supplied data.

### Optional M31 observation

`./gelt shadow-cycle --dry-run "$reports_dir/m30-spreads.json" docs/examples/shadow-status.synthetic.json`
appends an immutable observation to
`~/.gelt/journals/shadow_journal.observations.json`. The supplied statuses are
unavailable; they are not current risk or circuit-breaker state. No trade,
simulated fill, or decision is created.
