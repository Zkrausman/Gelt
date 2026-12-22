---
ticket: FLEET-596
scope: offline research statistics tests
base: 628fea67cc14c79d671057a7a483bbecb48fddcd
---

# Metamorphic statistics tests

`research/stats/test_metamorphic_stats.py` adds 11 stdlib tests.
This spec (`docs/specs/FLEET-596.md`) records their scope and results.
No production code or external data is involved.

- PBO and SPA preserve candidate permutations and common positive scaling.
  SPA keeps dates, counts and the control aligned. Bootstrap ratios and trade
  profit factor preserve units. Expectancy and CVaR scale with observations.
  Only distributional tail metrics are compared after reversing days.
- Fixed dyadic fixtures exercise exactly representable changes of units.
  Two selected seeds yield distinct draws and outputs on this fixture.
  Replaying the first after the second yields identical serialized results.
  No cross-version random sequence guarantee is assumed.
- Constant or undersized samples return explicit limitations. Nonfinite
  observations are rejected. Baseline uses synthetic rows and rational
  equity strings on its fixed nonempty calendar. Its pin field is a fixture
  prerequisite, with no file reads or claim of external provenance.
  Empty boards and missing daily marks fail validation.

## Offline verification

With sockets disabled, all commands exited 0.

```sh
python3 -m unittest research/stats/test_metamorphic_stats.py
python3 -S -m unittest discover -s research/stats
PYTHONHASHSEED=73 python3 -S -m unittest research/stats/test_metamorphic_stats.py
```

The runs passed 11, 20 and 11 tests respectively. These results check
statistical procedure only and provide no strategy qualification.
