---
ticket: FLEET-511
scope: offline research intake
profile: crypto-rules/v1
---

# From research to a synthetic signal check

Run from the repository root with Python 3.11+ and Go.

```sh
python3 -I -S research/intake/emit.py < research/intake/momentum.json
python3 -I -S research/intake/emit.py < research/intake/roc.json
go test -race ./pkg/backtest -run TestResearchIntake -count=1
```

`research/intake/emit.py` reads one UTF-8 JSON envelope. Redirect stdout to
a new file for the FLEET-498 registry. Check exit status before consuming it.
Only the packet is emitted. Harmless annotation names go to stderr.
Missing source URL or pinpoint fails with the field path even though Go
alone reports RESEARCH_ONLY. Missing rights or clock stops emission with
RESEARCH_ONLY. Unknown packet fields, agent directives, duplicates,
unsupported profiles and non-finite parameters fail closed. Go owns the
canonical digest and batch revision pins. Increment revision for any change
to evidence or rules. Neither validator establishes rights or source truth.

## Two BTC/USD research adaptations

- [momentum.json](../../research/intake/momentum.json) revision 2 cites
  [Liu and Tsyvinski, section 4.1, Tables 14–15](https://www.nber.org/system/files/working_papers/w24877/w24877.pdf)
  for weekly momentum. [Tsyvinski's Yale interview](https://news.yale.edu/2018/08/06/assessing-cryptocurrency-yale-economist-aleh-tsyvinski)
  supplies the strict gain above 20% over the preceding week (168 hours).
  We chose to exit at or below that threshold.
- [roc.json](../../research/intake/roc.json) follows
  [Gerritsen et al. (2020), Appendix A.4 and section 2.3](https://doi.org/10.1016/j.frl.2019.08.011).
  The appendix describes ten trading days and prints `B_t - B_(t-9)`.
  We follow the formula. Ten daily observations span nine intervals, or
  216 hours for 24/7 BTC. With positive prices, dividing that difference
  by the earlier price preserves its sign. Strategy 2 holds BTC only on a
  buy signal, so positive means enter and zero or negative means exit.
  The synthetic model leaves idle cash uninvested.

Both evaluate hourly, including between daily boundaries. The timing,
Alpaca profile, completed UTC bar clock, 2030 expiry and next-hour tests
are local choices. Neither packet replicates a paper's return series.
The prior matching session required by Wu and Pinsky cannot be expressed
as a trailing return. That candidate was removed.

## Evidence

`pkg/backtest/intake_test.go` runs the isolated CLI, pins both ACCEPTED
digests, checks missing evidence and malformed inputs, and calls Qualify.
Both packets declare synthetic-only. The built `cmd/gelt-qualify` returned
NOT_PROVED / native_config_required (exit 1, zero scored bars) before
reading any tape, using an empty plan object and synthetic placeholder.
No native holdout was available.

Separately, the focused race test passed with the same qualification adapter
and causal engine. Invented hourly closes start at 100, move to 121 or 101
at the first eligible close and return to 100. Knowledge time equals close.
Zero modeled costs and 100 initial model cash isolate next-bar entry and exit
timing. This verifies mechanics only. No profitability, hosted fills,
promotion, spend or execution authority follows.
