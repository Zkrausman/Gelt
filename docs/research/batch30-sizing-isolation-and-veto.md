# Batch 30 · Sizing at matched fees and a 21-session ETF veto

**Bounded InvVol lowered maximum drawdown in 12 of 12 comparisons
and raised net return in seven.** It improved net in five of six
120-session cases but only two of six daily LowVol cases. All 12 trailed
fixed sizing in partial 2023. Ten led in 2024. In partial 2025, all six
Coinbase cases led and all six Alpaca cases trailed.

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

## Sizing alone

Both accounts start with $500, including $50 idle. Fixed budgets stay
at $225 per sleeve. InvVol allocates $450 between $150 and $300 per
sleeve using 20 days of completed control returns and the existing
high-water rule. Both use the same 55/20 VolCap crypto signals and
charge 25/25 bp crypto and 5/5 bp ETF before stress. The 120-session
rotation checks every fifth ETF session. LowVol ranks daily.

At 2× on Alpaca, the 120-session InvVol advantage rises from
[Batch 29](batch29-120d-invvol-manifest.md)'s 0.020771 percentage points
to 0.908982 when fixed pays the same entry fee. In contrast, InvVol
trails matched LowVol by 4.621419 points on that venue.

Each full-window cell gives net return % / maximum drawdown %.
Differences are InvVol minus matched fixed net, in percentage points.
Only 2024 is a complete calendar year.

| ETF | Venue | Fees | Fixed 25/25 | InvVol | Full Δ | 2023 Δ | 2024 Δ | 2025 Δ |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| 120d | Coinbase | 1× | 104.031164 / 10.399634 | 105.108263 / 7.362691 | 1.077099 | -3.005277 | 2.093808 | 1.333949 |
| 120d | Coinbase | 2× | 100.699624 / 10.507616 | 106.289964 / 7.734395 | 5.590340 | -3.068184 | 5.519243 | 1.032527 |
| 120d | Coinbase | 3× | 97.384273 / 10.616831 | 104.372469 / 7.548759 | 6.988196 | -1.698025 | 5.067708 | 1.057036 |
| 120d | Alpaca | 1× | 108.265421 / 10.401833 | 104.856670 / 7.371905 | -3.408751 | -2.971050 | 2.176065 | -1.253150 |
| 120d | Alpaca | 2× | 105.137175 / 10.509846 | 106.046157 / 7.772537 | 0.908982 | -3.036533 | 5.561727 | -1.655781 |
| 120d | Alpaca | 3× | 102.024110 / 10.619093 | 104.048095 / 7.589196 | 2.023985 | -1.689794 | 5.114063 | -1.805491 |
| LowVol | Coinbase | 1× | 96.674617 / 7.511262 | 98.192360 / 5.986863 | 1.517743 | -0.888248 | 1.838334 | 0.157619 |
| LowVol | Coinbase | 2× | 91.810047 / 7.690409 | 92.107339 / 6.223567 | 0.297292 | -0.886197 | 0.690757 | 0.395239 |
| LowVol | Coinbase | 3× | 86.974947 / 7.872842 | 83.556530 / 6.658767 | -3.418417 | -0.889006 | -2.366764 | 0.706979 |
| LowVol | Alpaca | 1× | 100.908873 / 7.553014 | 97.078094 / 6.055291 | -3.830780 | -0.867844 | 1.933185 | -2.975341 |
| LowVol | Alpaca | 2× | 96.247599 / 7.732495 | 91.626179 / 6.369029 | -4.621419 | -0.866271 | 0.781825 | -2.553224 |
| LowVol | Alpaca | 3× | 91.614784 / 7.915266 | 84.249647 / 6.778555 | -7.365138 | -0.869547 | -1.506399 | -2.359866 |

## Winner veto

Before registering any veto manifests, the native screen found **21
vetoes among 631 winners**. An independent Fraction count agreed.

| Decision year | Eligible ETF opens | Winners | Vetoes |
|---|---:|---:|---:|
| 2023 from March 5 | 208 | 208 | 11 |
| 2024 | 252 | 252 | 8 |
| 2025 through September 10 | 171 | 171 | 2 |

Use the [Batch 27](batch27-trend200-manifest.md) daily LowVol baseline.
At each eligible ETF open, rank the five non-SPY funds by positive
120-session gain squared over 20-session return variance. For the winner
alone, compare its last completed close with the minimum of the 21
completed closes ending there. A tie or new low sends the sleeve to
cash for that decision. Never substitute the next fund. Exclude the
final liquidation open. Count each decision once, independent of venue,
fees or current holdings. A veto need not cause a transaction.

Compare each gated account with its ungated counterpart. Legacy fixed
keeps 15/25 bp crypto. InvVol keeps 25/25 bp. Differences below are
veto minus control net in points. The veto raised fixed net and reduced
drawdown in six of six cases, but the net advantage came from 2023.
It cost net return in every fixed case in 2024 and partial 2025.
With InvVol it raised full-window net in three cases and lowered
drawdown in one. At 2× it reduced InvVol net on both venues.
The results do not establish a consistent improvement.

| Sizing | Venue | Fees | LowVol | With veto | Full Δ | 2023 Δ | 2024 Δ | 2025 Δ |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| Fixed | Coinbase | 1× | 97.162898 / 7.506673 | 98.448315 / 7.154129 | 1.285417 | 2.018821 | -0.219274 | -0.845467 |
| Fixed | Coinbase | 2× | 92.779130 / 7.680996 | 93.655701 / 7.231777 | 0.876571 | 1.744174 | -0.160712 | -0.886324 |
| Fixed | Coinbase | 3× | 88.417445 / 7.858358 | 88.881770 / 7.497378 | 0.464325 | 1.465994 | -0.104439 | -0.929923 |
| Fixed | Alpaca | 1× | 101.356456 / 7.548416 | 102.641873 / 7.153641 | 1.285417 | 2.018821 | -0.218353 | -0.879382 |
| Fixed | Alpaca | 2× | 97.135810 / 7.723065 | 98.012381 / 7.231301 | 0.876571 | 1.744174 | -0.159909 | -0.918271 |
| Fixed | Alpaca | 3× | 92.936761 / 7.900755 | 93.401086 / 7.331272 | 0.464325 | 1.465994 | -0.103758 | -0.959294 |
| InvVol | Coinbase | 1× | 98.192360 / 5.986863 | 97.783032 / 5.942974 | -0.409328 | -0.689192 | 0.413623 | 0.047457 |
| InvVol | Coinbase | 2× | 92.107339 / 6.223567 | 91.319652 / 6.307534 | -0.787687 | -0.890544 | 0.417847 | -0.002424 |
| InvVol | Coinbase | 3× | 83.556530 / 6.658767 | 91.677070 / 6.722536 | 8.120540 | 1.331642 | -0.851618 | 4.439238 |
| InvVol | Alpaca | 1× | 97.078094 / 6.055291 | 97.303433 / 6.122196 | 0.225340 | -0.651265 | 0.401934 | 0.380871 |
| InvVol | Alpaca | 2× | 91.626179 / 6.369029 | 91.423096 / 6.485054 | -0.203083 | -0.852154 | 0.406510 | 0.312249 |
| InvVol | Alpaca | 3× | 84.249647 / 6.778555 | 84.256193 / 6.917632 | 0.006546 | 1.332917 | -1.650530 | 0.197428 |

## Evidence limits

The [compiled comparison](barbell500-unified-trainval-leaderboard.md)
uses 921 UTC days from March 5, 2023 through September 10, 2025.
The ETF history starts July 27, 2020 and supplies 1,288 sessions
including warm-up. All 90 tiers passed the descriptive gates with zero
breaker dates and zero dust. Each calendar return uses opening equity
carried from the prior slice. Only the local drawdown high resets.
The 270 annual slices compound back to their respective account totals.

[Exact scores and fee totals](batch30-sizing-isolation-and-veto.json)
use rational strings in full, 2023, 2024, 2025 order. Tables round only
after computing differences. [Reproduction and pins](../specs/FLEET-762.md)
cover both venues and all three fee tiers. No delay grid, tuning, sealed
evaluation, live execution or promotion was performed.
