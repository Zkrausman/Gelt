# Contributing

Start with the repository's [contributor guide](https://github.com/Zkrausman/Gelt/blob/master/CONTRIBUTING.md)
and [agent guardrails](https://github.com/Zkrausman/Gelt/blob/master/AGENTS.md).

Gelt supports Linux delivery. Keep offline analysis deterministic and supplied
data clearly labeled. Alpaca workflows are paper-only; the V2 workspace remains
execution-disabled, and real-money/live endpoints are locked.

For a change, read the relevant specification, keep the diff focused, add
deterministic tests for behavior changes, and include the exact verification
evidence in the pull request. Changes under `v2/` also need the Linux Node 22
checks and applicable browser acceptance. Do not run the operational
`./gelt.exe test-suite` without separate authorization.
