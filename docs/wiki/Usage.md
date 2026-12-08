# Usage

## Offline analytical commands

- `gelt options-chain --enrich INPUT.json --spot PRICE --rate RATE --as-of RFC3339`
  enriches one local option-chain JSON input. The caller supplies spot, rate,
  and analysis time. Missing, crossed, illiquid, stale, or invalid quotes do not
  receive invented IV or Greeks.
- `gelt scan-spreads ENRICHED_CHAIN.json STRUCTURES.json` evaluates only the
  explicitly listed vertical, iron-condor, straddle, or strangle structures.
  Incomplete input remains unavailable. The command does not select, rank, or
  recommend candidates.
- `gelt shadow-cycle --dry-run REPORT.json STATUS.json` appends an immutable
  observation to `~/.gelt/journals/shadow_journal.observations.json`. It does
  not write a trade record or simulated fill. Despite the name, it does persist
  an observation file; use an isolated home directory when testing if you want
  to keep that record separate.

The files in [`docs/examples`](https://github.com/Zkrausman/Gelt/tree/master/docs/examples)
are synthetic and use historical timestamps solely for deterministic
quickstart output.

## Local options desk

Run `npm --prefix v2 run dev --workspace web`, open
`http://127.0.0.1:3000/options-desk`, and choose M29, M30, or M31 JSON through
the file inputs. The app displays caller-supplied provenance, chart values,
coverage, and recorded statuses. It does not request provider credentials or
fetch market data for this route.

For command details, run `gelt options-chain --help`, `gelt scan-spreads --help`,
and `gelt shadow-cycle --help`.
