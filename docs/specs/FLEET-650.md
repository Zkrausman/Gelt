---
ticket: FLEET-650
base: 7463e3c9281795c07eab11b69f48e5782cb04449
scope: offline discovery and Train+Validation screening
tier3_locked: true
activation: false
---

# V5.2 discovery and screening

`research/factory/generator.py` accepts the three v5.2 features alongside
hourly v5 and hourly or daily v5.1. The default three-rule grammar stays
unchanged. Use `grammar_v52(timeframe)` to construct a separate proposal
batch for the existing factory `--proposals` input. The two six-symbol
rules use all shadow symbols. The pair example defines ETH/USD over
BTC/USD. The intake compiler validates alternative legal symbol sets.

`research/agent_discover/researcher.py` extends the existing three local
proposals with all three v5.2 hypotheses when a trend citation is present
alongside the existing momentum and reversion sources. This keeps earlier
briefs stable. The offline response path accepts mixed versions under the
same projection, citation, deduplication and family limits.

V5.2 canonical packet bytes come from the existing emitter without an LF.
The factory keeps its sorted compact JSON plus LF for candidate and ledger
identities. Reversing a pair changes its definition. Map the lexical output
rows by symbol before applying each asset's return and costs.

## Scoring boundary

`research/factory/screener.py` starts a new intake evaluator with exactly
max(21, window + 1, ATR period) completed bars before validation. Its
first possible allocation is for the first validation open. No training
book, stops or fills cross the boundary. ATR affects an existing holding
only after another close, when every retained range has its previous close.
The final close supplies a liquidation mark without another decision.

Keep Fraction calculations through allocation, turnover, marking and
liquidation. The existing statistics layer receives daily numeric returns.
One-way floors remain 25 bps on BTC and ETH and 50 on the other four
assets with 1×, 2× and 3× scenarios. Venue concordance and registration
still use the existing physically separate Train+Validation projections.
No change to qualification, the 0.000207247 BTC reserve or trading authority.

## Evidence

`research/factory/test_factory.py` exercises the intake oracle, reverse
symbol order, both intervals, mixed versions, cost stress, synthetic
overlap and the pre-cut Donchian breakout. The carried book would stay
long. The fresh book stays flat unless the last training close itself
breaks out. `research/agent_discover/test_discover.py` checks generated
briefs, validation and the in-process CLI handoff. The two discovery
suites use invented fixtures, temporary state and disabled sockets.
There is no historical result, paid inference, holdout read or promotion.
