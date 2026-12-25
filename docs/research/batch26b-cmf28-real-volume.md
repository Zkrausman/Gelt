# Batch 26B · Native-volume CMF28 versus VolCap

**Train+Val only · NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true · holdout_materialized: false**

**Reject CMF28 as a replacement for VolCap.** It earned less and had a
deeper maximum drawdown in all 12 standalone and all 16 combined audit
comparisons. Thirteen of 16 CMF28 accounts triggered the breaker. Ten
finished below $500 with enforcement. VolCap triggered none.

These are historical simulations over the same 921 UTC days from
2023-03-05 through 2025-09-10. The fee and delay scenarios overlap.
They do not provide independent replications or out-of-sample evidence.

At 40 bp per side with no extra delay, Coinbase BTC/ETH CMF28 lost
36.89% while Alpaca CMF28 gained 112.09%. The Coinbase sleeve refused
345 entries below the $150 floor. Alpaca refused none. The venue gap
makes the positive Alpaca result a poor guide to Coinbase performance.

## Standalone $225 sleeve

Each rule column gives **net return / maximum drawdown**, in percent.
The final column counts completed CMF28 trades and refused entries.
Fees apply on both sides. A lag of one adds one day to the decision.
CMF28 weights close location by native base-asset volume over days
t−29 through t−2. The unweighted and price-only controls use the same
window. VolCap uses its original 55/20 breakout and strict 4% entry
volatility ceiling. Each entry must fund $150 gross after costs.

| Universe | Side bp | Lag | CMF28 | Unweighted | Price only | VolCap | Trades / refusals |
|---|---:|---:|---:|---:|---:|---:|---:|
| Coinbase BTC/ETH | 40 | 0 | -36.885220 / 48.811701 | 37.052337 / 48.588527 | 72.290748 / 32.496522 | 139.215175 / 15.821773 | 55 / 345 |
| Coinbase BTC/ETH | 40 | 1 | -33.206605 / 49.221197 | 65.840394 / 44.716811 | 45.572544 / 37.529445 | 143.502121 / 14.769104 | 55 / 345 |
| Coinbase BTC/ETH | 50 | 0 | -38.645722 / 42.999123 | 19.175302 / 51.113340 | 53.478468 / 35.951802 | 137.052989 / 16.247499 | 53 / 377 |
| Coinbase BTC/ETH | 50 | 1 | -33.085652 / 41.394921 | 48.443660 / 47.905101 | 17.270597 / 41.121731 | 141.323211 / 15.187042 | 53 / 377 |
| Alpaca BTC/ETH | 40 | 0 | 112.087801 / 36.186365 | 76.359847 / 40.119781 | 56.901961 / 35.209850 | 148.895964 / 14.121792 | 64 / 0 |
| Alpaca BTC/ETH | 40 | 1 | 107.755238 / 33.596079 | 114.936405 / 35.396109 | 60.900997 / 34.355040 | 150.759649 / 13.104525 | 64 / 0 |
| Alpaca BTC/ETH | 50 | 0 | 97.373588 / 38.328304 | 62.536314 / 43.207744 | 35.029636 / 38.482953 | 146.914215 / 14.376367 | 64 / 0 |
| Alpaca BTC/ETH | 50 | 1 | 92.767510 / 35.818549 | 104.774634 / 37.877525 | 39.720040 / 37.382038 | 148.765845 / 13.354690 | 64 / 0 |
| Coinbase six | 40 | 0 | 7.383307 / 65.650059 | 29.171149 / 43.257968 | -37.857393 / 42.423577 | 129.226151 / 26.022235 | 159 / 0 |
| Coinbase six | 40 | 1 | 39.929020 / 63.409679 | 72.084179 / 52.041619 | -34.821129 / 40.782139 | 139.384394 / 24.201304 | 159 / 0 |
| Coinbase six | 50 | 0 | -37.057276 / 67.934438 | -11.963159 / 54.671324 | -39.236599 / 43.480092 | 126.619728 / 26.389036 | 142 / 180 |
| Coinbase six | 50 | 1 | -35.882903 / 70.720456 | 41.774620 / 60.079846 | -33.048826 / 38.883393 | 136.745415 / 24.553374 | 142 / 180 |

The six-coin test adds AVAX, LINK, LTC and SOL on Coinbase only.
CMF28 gained at 40 bp and lost at 50 bp under both delays. Maximum
drawdown exceeded 63% in every six-coin CMF28 run.

## Combined $500 account

Each account pairs BTC/ETH with the same Macro-6 low-volatility ETF
sleeve. Fixed uses $225 per sleeve. The Batch 23 split bounds each sleeve
at $150–$300 using 20 prior daily returns of the fixed VolCap controls.
Both leave $50 in reserve. The owner's 0.000207247 BTC stays outside the
simulation. At 1× the charges are 5 bp per ETF side and 25 bp per crypto
side. At 2× they double. Lag 1 delays each leg by one of its own sessions.

**Audit** continues to mark and trade through breaches. **Enforced** stops
new entries after the first breach and sells at each market's next open.
Each return / drawdown pair is in percent. H counts distinct entries at or
below $425 and P counts distinct entries at or beyond 15% drawdown from
the running high. The two counts can overlap. VolCap had H/P of 0/0
throughout, so its audit and enforced paths coincide.

| Venue | Cost | Lag | Split | VolCap net / DD | CMF28 audit net / DD | Audit H/P | First breach | CMF28 enforced net / DD | Enforced H/P |
|---|---:|---:|---|---:|---:|---:|---|---:|---:|
| Coinbase | 1× | 0 | Fixed | 96.674616 / 7.511261 | 46.001672 / 15.443906 | 0/1 | 2024-08-06 | 10.121828 / 15.443906 | 0/1 |
| Coinbase | 1× | 0 | InvVol | 98.192360 / 5.986862 | 68.656417 / 14.335697 | 0/0 | — | 68.656417 / 14.335697 | 0/0 |
| Coinbase | 1× | 1 | Fixed | 98.792835 / 7.205333 | 54.367330 / 15.741569 | 0/2 | 2024-08-06 | 11.862116 / 15.741569 | 0/1 |
| Coinbase | 1× | 1 | InvVol | 101.976284 / 6.416324 | 80.843310 / 19.757745 | 0/6 | 2024-08-04 | 12.485392 / 17.561961 | 0/1 |
| Coinbase | 2× | 0 | Fixed | 91.810047 / 7.690409 | 12.745626 / 17.201648 | 0/3 | 2023-10-04 | -10.748067 / 15.031973 | 0/1 |
| Coinbase | 2× | 0 | InvVol | 92.107338 / 6.223566 | 7.183846 / 18.922080 | 1/8 | 2023-06-15 | -10.567870 / 15.234731 | 0/1 |
| Coinbase | 2× | 1 | Fixed | 93.951325 / 7.273817 | 15.467336 / 15.469328 | 0/1 | 2023-10-28 | -12.751130 / 15.389926 | 0/1 |
| Coinbase | 2× | 1 | InvVol | 97.114227 / 6.512352 | 26.334139 / 24.298914 | 0/11 | 2023-10-28 | -12.751130 / 15.389926 | 0/1 |
| Alpaca | 1× | 0 | Fixed | 100.908873 / 7.553013 | 92.048103 / 15.617816 | 0/3 | 2023-06-15 | -9.887215 / 15.149206 | 0/1 |
| Alpaca | 1× | 0 | InvVol | 97.078093 / 6.055291 | 88.862429 / 18.406301 | 0/9 | 2023-05-22 | -10.959172 / 15.020469 | 0/1 |
| Alpaca | 1× | 1 | Fixed | 101.933466 / 7.202645 | 90.124875 / 14.684674 | 0/0 | — | 90.124875 / 14.684674 | 0/0 |
| Alpaca | 1× | 1 | InvVol | 101.536304 / 6.467817 | 86.686977 / 14.684674 | 0/0 | — | 86.686977 / 14.684674 | 0/0 |
| Alpaca | 2× | 0 | Fixed | 96.247598 / 7.732495 | 73.954316 / 18.707343 | 1/8 | 2023-05-18 | -11.382818 / 15.203912 | 0/1 |
| Alpaca | 2× | 0 | InvVol | 91.626179 / 6.369029 | 79.405496 / 21.987545 | 8/10 | 2023-05-12 | -11.632911 / 15.430686 | 0/1 |
| Alpaca | 2× | 1 | Fixed | 97.300510 / 7.271121 | 72.101259 / 17.919737 | 3/10 | 2023-06-15 | -11.802140 / 15.360004 | 0/1 |
| Alpaca | 2× | 1 | InvVol | 96.638404 / 6.677132 | 91.592990 / 17.919737 | 3/9 | 2023-06-15 | -11.802140 / 15.360004 | 0/1 |

**At double costs, enforcement reversed every CMF28 gain.** All eight
audit paths ended positive. All eight enforced paths halted at a loss.
At 1× only the Coinbase inverse-volatility account with no extra lag
and the two delayed Alpaca accounts avoided the breaker.

The deepest Coinbase CMF28 audit decline was 24.298914% in the 2×
delayed inverse-volatility book. It peaked on 2024-03-12, bottomed on
2024-08-06 and recovered on 2025-07-21. On Alpaca, the 2× inverse-volatility
book without extra lag fell 21.987545% from 2023-04-12 to 2023-10-20
and recovered on 2024-02-09. Both corresponding enforced books stopped in 2023. An audit recovery does not restore a halted account.

## Evidence and limits

The [aggregate receipt](batch26b-cmf28-real-volume.json) retains exact
fractions for net returns, maximum drawdown and each episode's depth,
with peak, trough and recovery dates. A null recovery denotes an episode
still open on the last mark. Percentage columns use the existing display
convention of truncation toward zero at six places. Neither the audit
nor the stopped simulation establishes executable fills.

The [input pins and verification](../specs/FLEET-735.md) identify the two
private native-volume partitions and the ETF history. All eight crypto
series passed the 921-day integrity checks. The [Batch 26B protocol](../specs/FLEET-Wave-23B.md)
and [signal definitions](batch26-cmf28-readiness.md) were unchanged.
No holdout was accessed or materialized. No qualification or activation.
