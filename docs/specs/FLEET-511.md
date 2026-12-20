---
ticket: FLEET-511
scope: offline research intake
profile: crypto-rules/v1
---

# From research to a synthetic signal check

Run from the repository root with Python 3.11+ and Go.

```sh
python3 -I -S research/intake/emit.py < research/intake/momentum.json
python3 -I -S research/intake/emit.py < research/intake/reversal.json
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

- [momentum.json](../../research/intake/momentum.json) uses
  [Tsyvinski's Yale interview](https://news.yale.edu/2018/08/06/assessing-cryptocurrency-yale-economist-aleh-tsyvinski),
  the momentum answer's strict weekly gain above 20%. We use 168 hourly
  intervals, exiting at or below the threshold.
- [reversal.json](../../research/intake/reversal.json) uses the long leg of
  [Wu and Pinsky, JRFM 19(9), 692](https://www.mdpi.com/1911-8074/19/9/692),
  section 4.1 equation (5). They use the previous matching 12-hour session.
  We use a rolling 12-hour return below zero, exiting to cash at or above
  zero. The registered feature cannot select lagged day/night sessions.

The hourly decision schedule, long/cash exits, Alpaca profile, completed
UTC bar clock, 2030 expiry and next-hour hypotheses are local design
choices. No historical data license is asserted. BRK150 requires a range
comparison unavailable in this profile.

## Evidence

`pkg/backtest/intake_test.go` runs the isolated CLI, pins both ACCEPTED
digests, checks missing evidence and malformed inputs, and calls Qualify.
Both packets declare synthetic-only. The built `cmd/gelt-qualify` returned
NOT_PROVED / native_config_required (exit 1, zero scored bars) before
reading any tape, using an empty plan object and synthetic placeholder.
No native holdout was available.

Separately, the focused race test passed with the same qualification adapter
and causal engine. Invented hourly closes start at 100, move to 121 or 99
at the first eligible close and return to 100. Knowledge time equals close.
Zero modeled costs and 100 initial model cash isolate next-bar entry and exit
timing. This verifies mechanics only. No profitability, hosted fills,
promotion, spend or execution authority follows.
