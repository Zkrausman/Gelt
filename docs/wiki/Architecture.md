# Architecture

```mermaid
flowchart LR
  Inputs["Supplied CSV/JSON"] --> CLI["Go CLI · cmd/gelt"]
  CLI --> Pricing["pkg/pricing"]
  CLI --> Risk["pkg/risk"]
  CLI --> Replay["pkg/backtest"]
  Pricing --> Reports["Explicit JSON reports"]
  Risk --> Reports
  Replay --> Reports
  Reports --> Journal["Optional local M31 observation"]
  Reports --> Desk["V2 local options desk"]
  Files["User-selected local files"] --> Desk
  Operator["Explicit paper operator"] --> Paper["Alpaca paper-only adapters"]
  Paper --> Endpoint["Exact paper endpoint"]
```

The offline analytical path operates on supplied CSV/JSON. `options-chain
--enrich` applies European Black–Scholes assumptions to supplied quotes and
caller-provided market inputs. `scan-spreads` accepts only explicitly named
hypothetical structures. `shadow-cycle --dry-run` appends a descriptive local
observation. The desk parses user-selected report files in the browser.

The paper workflow is separate from offline analysis and is restricted to
Alpaca paper endpoints. Real-money/live endpoints are locked. See the repository
[architecture context](https://github.com/Zkrausman/Gelt/blob/master/.context/architecture.md)
and [agent guardrails](https://github.com/Zkrausman/Gelt/blob/master/AGENTS.md).
