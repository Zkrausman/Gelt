# Batch 34 · ETF pullbacks and defined-risk verticals

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

At double costs, the pullback sleeve earned **1.11% in 2022** and **4.87%
in Train+Val**. It had smaller drawdowns and much lower returns than
daily LowVol. The nine bear-market trips give little evidence about
repeatability. Positive correlations in both periods rule out a claim of
zero measured correlation. No combined portfolio was tested.

## Historical ETF results

Each window starts flat with $225 available for fractional shares and
$275 idle. Net return and maximum drawdown use the entire $500 account.
Costs are in dollars. There is no commission. The adverse execution
allowance is 5, 10 or 15 bp on each side. All trades close by the final
open. The two accounts use the same session calendar and cost schedule.

| Window | Cost | Pullback net % | Max DD % | Costs | LowVol net % | Max DD % | Costs | Pearson r |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | 1.409452 | 0.992855 | 1.489203 | 17.050869 | 15.439780 | 0.942649 | 0.167382355 |
| 2022 | 2× | 1.110553 | 1.071923 | 2.976562 | 16.853916 | 15.441928 | 1.884356 | 0.164739967 |
| 2022 | 3× | 0.812108 | 1.150955 | 4.461320 | 16.657160 | 15.444077 | 2.825122 | 0.161850892 |
| Train+Val | 1× | 8.454427 | 4.335508 | 17.929781 | 33.951136 | 6.221204 | 13.113368 | 0.250306354 |
| Train+Val | 2× | 4.866039 | 5.556256 | 35.841650 | 31.170930 | 6.610585 | 26.168648 | 0.248684942 |
| Train+Val | 3× | 1.281233 | 6.852735 | 53.735635 | 28.426638 | 7.144400 | 39.143932 | 0.246761874 |

- January 3 through December 30, 2022 covered 251 sessions. Pullback
  completed nine trips and LowVol completed four at every cost. LowVol
  crossed 15% peak drawdown once per tier. Earlier Batch 18 carried prior
  positions and gains into 2022. This test resets both books.
- January 3, 2023 through September 10, 2025 UTC covered 674 sessions.
  Pullback completed 109 trips and LowVol completed 58 at every cost.
  Neither crossed 15% drawdown. No account reached $425 in either window.
  Breaches are counted on entry and the diagnostic paths continue.
- Pearson uses paired simple account returns between consecutive post-cost
  open marks, including the first mark relative to $500 and cash sessions.
  Exact integer moments precede truncation toward zero at nine decimal
  places. A constant series yields null. The [JSON](batch34-orthogonal-meanrev-and-options.json)
  stores exact net and DD ratios and costs, including recurring fractions.

### Rule and inputs

[Batch 13](../specs/FLEET-681.md) tested a ten-session pullback with a
SPY trend gate and longer hold. Here each of GLD, QQQ, SMH, TLT and XLE
must close strictly above its own 200-session average, including that
close. Require a negative three-session return and simple RSI(2) at
most 10. RSI is 100 times gains divided by total absolute movement over
the two changes. Flat pairs fail. Buy the deepest decline, breaking ties
alphabetically. SPY stays in the validated calendar panel only.

Execute completed-close signals at the next session open. At entry,
target 12% annualized volatility using the last 20 simple close returns,
population variance and 252 sessions per year. Round the fee-inclusive
budget down to cents, capped at $225 and available cash. Zero variance
or less than $100 before buy costs leaves cash. No resizing, substitution
or same-open reentry. Sell after one to five sessions on recovery to
the three-close average or at the fifth open after entry. The control
uses the existing daily macro6_lowvol_60 ranking by positive 120-session
gain over 20-session volatility.

Only the physically cutoff-safe trainval-macro-etf-6-1d directory is read.
The JSON records its absolute location, Batch 8 manifest identity and
1,288-session pin. The manifest binds all six payload hashes. Earlier
bars warm indicators only. No overlapping catalogs, sealed data or
network market inputs are required.

## Options · synthetic fixtures only

**Historical options evidence is unavailable.** This ticket authorized
no real options corpus. These are deterministic indicative fixtures
with standard terms, one assumed contract and paired natural fills.
They give no estimate of OPRA liquidity, assignment risk or returns.

The optional selector considers adjacent same-root, same-expiry and
same-right strikes on the first observation only. Each leg must satisfy
10,000 × (ask − bid) / ask ≤ 150. Also require the combined bid/ask
widths divided by the natural entry premium to be at most 150 bp.
Use the ask to buy and bid to sell. Rank eligible directions by lowest
fee-inclusive maximum loss, preserving collector order and then debit
on ties. Commit at most the lesser of cash and $75 across all roots.
Keep the original legs until the close threshold or final capture.
Missing marks fail the run. No quote is interpolated.

| Fixture | 1× | 2× | 3× |
|---|---:|---:|---:|
| $0.50 wide, $30 credit, 150 bp · realized USD | 7.40 | 4.80 | 2.20 |
| $1 wide, $40 debit, 150 bp · realized USD | −23.60 | −26.20 | −28.80 |
| Debit just above 150 bp | NONE | NONE | NONE |
| $74 debit, $0.25 base fee per leg | −56.00 | NONE | NONE |
| $1 wide, $30 credit, zero fees and drag | NONE | NONE | NONE |

The first three fixtures use $0.65 per leg per side before stress.
The $30 credit on a $1 width leaves $70 net loss but needs $100 gross
collateral even before fees. The gross rejection fixture makes the
opposite debit orientation ineligible. The live unlock threshold remains
fixed at options_live_unlock_usd: "2500.00" with no activation path.
