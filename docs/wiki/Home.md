# Gelt

![Gelt mark](https://raw.githubusercontent.com/Zkrausman/Gelt/master/docs/assets/gelt-mark.png)

Gelt is a local-first Go project for supplied-data analysis, options pricing,
descriptive risk reports, deterministic backtests, and explicitly scoped paper
workflows. Start with the repository [README](https://github.com/Zkrausman/Gelt#readme).

The M29–M32 analytical path uses files and browser-local parsing:

1. Enrich one supplied chain with caller-provided spot, rate, and as-of time.
2. Analyze only the hypothetical structures in the supplied spread file.
3. Optionally record an immutable caller-supplied observation.
4. View the selected JSON reports in the local options desk.

All data remains labeled supplied and unverified. This path does not fetch
quotes, request credentials, select a trade, create a fill, or place an order.
Real-money/live endpoints are locked; paper workflows are Alpaca-only.

![Synthetic options desk preview](https://raw.githubusercontent.com/Zkrausman/Gelt/master/docs/assets/options-desk-desktop.png)

## Pages

- [Quickstart](Quickstart) — build and run the synthetic offline example.
- [Architecture](Architecture) — report flow and paper-only boundary.
- [Usage](Usage) — M29/M30/M31/M32 command and report behavior.
- [Testing](Testing) — Linux Go and Node 22 verification.
- [Contributing](Contributing) — scope, safety, verification, and pull requests.
