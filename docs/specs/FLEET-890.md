---
ticket: FLEET-890
issue: 790
base: af85cc2f2be272b8f4e5a152ae0ea67cab650dea
tier: 1
evidence: synthetic
tier3_locked: true
---

# Restore the barbell command in the wiring fixture

Five of six guard tests failed because the miniature Git repositories
lacked `cmd/gelt-barbell-paper/main.go`. Adding `"barbell-paper"` to
`CMDS` in `test/shadow_e2e/test_guard.py` lets the existing setup create
that entry point. Only the fixture list and this spec changed. All
assertions and `scripts/diff_guard.py` remain unchanged.

With Python 3.12.14, `python3 -m unittest test/shadow_e2e/test_guard.py`
produced the following output after the fix.

```text
......
----------------------------------------------------------------------
Ran 6 tests in 1.475s

OK
```

The local Python 3.14 installation resolves its standard-library `test`
package before the checkout's namespace. Direct discovery with
`python3 -m unittest discover -s test/shadow_e2e -p test_guard.py` also
passed all six tests on that interpreter.
