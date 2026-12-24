# Batch 22 · Can a trailing exit or switch margin improve the $500 barbell?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Pinned Train+Val from 2023-03-05 through 2025-09-10 UTC. See the [frozen rules](../specs/FLEET-717.md) and [all parameter results](batch22-chandelier-hysteresis.json).

- **Combined changes** versus control · 9/12 higher net, 12/12 larger maximum drawdown.
- **Chandelier alone** · 9/12 higher net, 12/12 larger maximum drawdown.
- **Switch margin alone** · 6/12 higher net, 6/12 larger maximum drawdown.
- Enabling the defensive fallback left the combined center’s reported metrics and rolling extremes unchanged in 12/12 cases. See the separate 2022 test below.

## Paired account results

Control uses crypto_55_20_volcap with macro6_lowvol_60. Trail replaces the 20-day low exit with a close at or below the highest held close less 3 × 20-day average true range. The peak starts on the fill day. Entry still requires a 55-day breakout and less than 4% 20-day return volatility. BTC/USD and ETH/USD compete for one position.

Margin adds a strict 5% advantage over the positive incumbent’s 120-session gain / 20-session volatility. Defense switches to positive 60-session GLD/TLT gains only if QQQ, SMH and XLE have no eligible score. Both combines Trail and Margin. SPY supplies the ETF calendar and is excluded from ranking.

The two fee-inclusive $225 sleeves retain their cash and leave $50 idle. Next-open taker costs start at 25 bp crypto and 5 bp ETF each way. Lag 1 adds one available open of that market. A delayed switch can reach the book after the next decision. ETF marks carry over closures. H/P counts episodes at equity ≤$425 or peak loss ≥15%. Continue the audit after breaches. These are hypothetical fills and overlapping histories.

Each cell is **net % / max DD % / H / P**. Truncate percentages to six places.

Venue | Cost | Lag | Control | Trail | Margin | Margin + defense | Both | Both + defense
---|---:|---:|---|---|---|---|---|---
coinbase | 1× | 0 | 96.674616 / 7.511261 / 0 / 0 | 90.945204 / 9.369671 / 0 / 0 | 93.826276 / 7.664857 / 0 / 0 | 93.826276 / 7.664857 / 0 / 0 | 88.096863 / 9.566749 / 0 / 0 | 88.096863 / 9.566749 / 0 / 0
alpaca | 1× | 0 | 100.908873 / 7.553013 / 0 / 0 | 115.040177 / 11.404553 / 0 / 0 | 98.060532 / 7.707431 / 0 / 0 | 98.060532 / 7.707431 / 0 / 0 | 112.191836 / 11.610246 / 0 / 0 | 112.191836 / 11.610246 / 0 / 0
coinbase | 2× | 0 | 91.810047 / 7.690409 / 0 / 0 | 86.355647 / 9.567662 / 0 / 0 | 89.447284 / 7.838978 / 0 / 0 | 89.447284 / 7.838978 / 0 / 0 | 83.992884 / 9.757794 / 0 / 0 | 83.992884 / 9.757794 / 0 / 0
alpaca | 2× | 0 | 96.247598 / 7.732495 / 0 / 0 | 110.616672 / 11.595092 / 0 / 0 | 93.884836 / 7.881847 / 0 / 0 | 93.884836 / 7.881847 / 0 / 0 | 108.253910 / 11.792392 / 0 / 0 | 108.253910 / 11.792392 / 0 / 0
coinbase | 3× | 0 | 86.974947 / 7.872841 / 0 / 0 | 81.793975 / 9.769247 / 0 / 0 | 85.080254 / 8.016695 / 0 / 0 | 85.080254 / 8.016695 / 0 / 0 | 79.899283 / 9.952878 / 0 / 0 | 79.899283 / 9.952878 / 0 / 0
alpaca | 3× | 0 | 91.614784 / 7.915265 / 0 / 0 | 106.221848 / 11.787385 / 0 / 0 | 89.720091 / 8.059865 / 0 / 0 | 89.720091 / 8.059865 / 0 / 0 | 104.327155 / 11.976822 / 0 / 0 | 104.327155 / 11.976822 / 0 / 0
coinbase | 1× | 1 | 98.792835 / 7.205333 / 0 / 0 | 104.965785 / 8.004687 / 0 / 0 | 101.064303 / 7.183120 / 0 / 0 | 101.064303 / 7.183120 / 0 / 0 | 107.237252 / 8.035085 / 0 / 0 | 107.237252 / 8.035085 / 0 / 0
alpaca | 1× | 1 | 101.933466 / 7.202645 / 0 / 0 | 133.696189 / 10.291147 / 0 / 0 | 104.204934 / 7.180431 / 0 / 0 | 104.204934 / 7.180431 / 0 / 0 | 135.967657 / 10.367828 / 0 / 0 | 135.967657 / 10.367828 / 0 / 0
coinbase | 2× | 1 | 93.951325 / 7.273817 / 0 / 0 | 100.569940 / 8.219198 / 0 / 0 | 96.012541 / 7.265141 / 0 / 0 | 96.012541 / 7.265141 / 0 / 0 | 102.631156 / 8.262013 / 0 / 0 | 102.631156 / 8.262013 / 0 / 0
alpaca | 2× | 1 | 97.300510 / 7.271121 / 0 / 0 | 129.418050 / 10.362531 / 0 / 0 | 99.361726 / 7.262440 / 0 / 0 | 99.361726 / 7.262440 / 0 / 0 | 131.479266 / 10.468200 / 0 / 0 | 131.479266 / 10.468200 / 0 / 0
coinbase | 3× | 1 | 89.129185 / 7.498079 / 0 / 0 | 96.190980 / 8.438254 / 0 / 0 | 91.004902 / 7.470816 / 0 / 0 | 91.004902 / 7.470816 / 0 / 0 | 98.066697 / 8.493064 / 0 / 0 | 98.066697 / 8.493064 / 0 / 0
alpaca | 3× | 1 | 92.685891 / 7.350454 / 0 / 0 | 125.158080 / 10.435490 / 0 / 0 | 94.561608 / 7.345178 / 0 / 0 | 94.561608 / 7.345178 / 0 / 0 | 127.033798 / 10.569579 / 0 / 0 | 127.033798 / 10.569579 / 0 / 0

## Turnover

Cells show **count / annual rate / busiest 365 days**. Count completed crypto trips and ETF symbol changes including cash, once per rotation. The reference limits are 30 trips and 60 changes per year. Turnover is independent of breaker stability.

Venue | Cost | Lag | Crypto control | Trail | ETF control | Margin | Margin + defense
---|---:|---:|---|---|---|---|---
coinbase | 1× | 0 | 9 / 3.570652 / 6 | 8 / 3.173913 / 5 | 53 / 21.027173 / 25 | 43 / 17.059782 / 21 | 43 / 17.059782 / 21
alpaca | 1× | 0 | 8 / 3.173913 / 5 | 6 / 2.380434 / 4 | 53 / 21.027173 / 25 | 43 / 17.059782 / 21 | 43 / 17.059782 / 21
coinbase | 2× | 0 | 9 / 3.570652 / 6 | 8 / 3.173913 / 5 | 53 / 21.027173 / 25 | 43 / 17.059782 / 21 | 43 / 17.059782 / 21
alpaca | 2× | 0 | 8 / 3.173913 / 5 | 6 / 2.380434 / 4 | 53 / 21.027173 / 25 | 43 / 17.059782 / 21 | 43 / 17.059782 / 21
coinbase | 3× | 0 | 9 / 3.570652 / 6 | 8 / 3.173913 / 5 | 53 / 21.027173 / 25 | 43 / 17.059782 / 21 | 43 / 17.059782 / 21
alpaca | 3× | 0 | 8 / 3.173913 / 5 | 6 / 2.380434 / 4 | 53 / 21.027173 / 25 | 43 / 17.059782 / 21 | 43 / 17.059782 / 21
coinbase | 1× | 1 | 9 / 3.570652 / 6 | 7 / 2.777173 / 4 | 53 / 21.027173 / 25 | 57 / 22.614130 / 29 | 57 / 22.614130 / 29
alpaca | 1× | 1 | 8 / 3.173913 / 5 | 5 / 1.983695 / 3 | 53 / 21.027173 / 25 | 57 / 22.614130 / 29 | 57 / 22.614130 / 29
coinbase | 2× | 1 | 9 / 3.570652 / 6 | 7 / 2.777173 / 4 | 53 / 21.027173 / 25 | 57 / 22.614130 / 29 | 57 / 22.614130 / 29
alpaca | 2× | 1 | 8 / 3.173913 / 5 | 5 / 1.983695 / 3 | 53 / 21.027173 / 25 | 57 / 22.614130 / 29 | 57 / 22.614130 / 29
coinbase | 3× | 1 | 9 / 3.570652 / 6 | 7 / 2.777173 / 4 | 53 / 21.027173 / 25 | 57 / 22.614130 / 29 | 57 / 22.614130 / 29
alpaca | 3× | 1 | 8 / 3.173913 / 5 | 5 / 1.983695 / 3 | 53 / 21.027173 / 25 | 57 / 22.614130 / 29 | 57 / 22.614130 / 29

## Six-month stress

Each path supplies 737 overlapping six-calendar-month slices. Positions and cash carry through. Each slice resets its peak and uses its own opening equity for net return. Report the earliest tied window for each extreme separately. The JSON covers every variant.

Venue | Cost | Lag | Book | Lowest net % | Window | Highest DD % | Window | Slices tripped
---|---:|---:|---|---:|---|---:|---|---:
coinbase | 1× | 0 | Control | -2.893478 | 2023-04-04 to 2023-10-04 | 7.511261 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 0 | Trail | -3.636660 | 2023-04-04 to 2023-10-04 | 9.369671 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 0 | Margin | -4.379505 | 2023-04-04 to 2023-10-04 | 7.664857 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 0 | Margin + defense | -4.379505 | 2023-04-04 to 2023-10-04 | 7.664857 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 0 | Both | -5.122687 | 2023-04-04 to 2023-10-04 | 9.566749 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 0 | Both + defense | -5.122687 | 2023-04-04 to 2023-10-04 | 9.566749 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | Control | -2.879659 | 2023-04-04 to 2023-10-04 | 7.553013 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | Trail | -6.287037 | 2024-04-09 to 2024-10-09 | 11.404553 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | Margin | -4.365685 | 2023-04-04 to 2023-10-04 | 7.707431 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | Margin + defense | -4.365685 | 2023-04-04 to 2023-10-04 | 7.707431 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | Both | -6.439941 | 2024-04-09 to 2024-10-09 | 11.610246 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 0 | Both + defense | -6.439941 | 2024-04-09 to 2024-10-09 | 11.610246 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | Control | -3.570367 | 2023-04-04 to 2023-10-04 | 7.690409 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | Trail | -4.311008 | 2023-04-04 to 2023-10-04 | 9.567662 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | Margin | -4.960659 | 2023-04-04 to 2023-10-04 | 7.838978 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | Margin + defense | -4.960659 | 2023-04-04 to 2023-10-04 | 7.838978 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | Both | -5.701299 | 2023-04-04 to 2023-10-04 | 9.757794 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 0 | Both + defense | -5.701299 | 2023-04-04 to 2023-10-04 | 9.757794 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | Control | -3.556595 | 2023-04-04 to 2023-10-04 | 7.732495 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | Trail | -6.655697 | 2024-04-09 to 2024-10-09 | 11.595092 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | Margin | -4.946886 | 2023-04-04 to 2023-10-04 | 7.881847 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | Margin + defense | -4.946886 | 2023-04-04 to 2023-10-04 | 7.881847 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | Both | -6.758528 | 2024-04-09 to 2024-10-09 | 11.792392 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 0 | Both + defense | -6.758528 | 2024-04-09 to 2024-10-09 | 11.792392 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | Control | -4.244225 | 2023-04-04 to 2023-10-04 | 7.872841 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | Trail | -4.982331 | 2023-04-04 to 2023-10-04 | 9.769247 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | Margin | -5.522791 | 2023-04-04 to 2023-10-04 | 8.016695 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | Margin + defense | -5.522791 | 2023-04-04 to 2023-10-04 | 8.016695 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | Both | -6.260898 | 2023-04-04 to 2023-10-04 | 9.952878 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 0 | Both + defense | -6.260898 | 2023-04-04 to 2023-10-04 | 9.952878 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | Control | -4.230499 | 2023-04-04 to 2023-10-04 | 7.915265 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | Trail | -7.030289 | 2024-04-09 to 2024-10-09 | 11.787385 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | Margin | -5.509066 | 2023-04-04 to 2023-10-04 | 8.059865 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | Margin + defense | -5.509066 | 2023-04-04 to 2023-10-04 | 8.059865 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | Both | -7.081917 | 2024-04-09 to 2024-10-09 | 11.976822 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 0 | Both + defense | -7.081917 | 2024-04-09 to 2024-10-09 | 11.976822 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 1 | Control | -2.895602 | 2023-04-04 to 2023-10-04 | 7.205333 | 2023-09-20 to 2024-03-20 | 0
coinbase | 1× | 1 | Trail | -3.942848 | 2023-04-04 to 2023-10-04 | 8.004687 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 1 | Margin | -1.695824 | 2023-04-04 to 2023-10-04 | 7.183120 | 2023-09-20 to 2024-03-20 | 0
coinbase | 1× | 1 | Margin + defense | -1.695824 | 2023-04-04 to 2023-10-04 | 7.183120 | 2023-09-20 to 2024-03-20 | 0
coinbase | 1× | 1 | Both | -2.743070 | 2023-04-04 to 2023-10-04 | 8.035085 | 2023-10-22 to 2024-04-22 | 0
coinbase | 1× | 1 | Both + defense | -2.743070 | 2023-04-04 to 2023-10-04 | 8.035085 | 2023-10-22 to 2024-04-22 | 0
alpaca | 1× | 1 | Control | -2.887281 | 2023-04-04 to 2023-10-04 | 7.202645 | 2023-09-20 to 2024-03-20 | 0
alpaca | 1× | 1 | Trail | -3.831634 | 2024-04-11 to 2024-10-11 | 10.291147 | 2023-10-18 to 2024-04-18 | 0
alpaca | 1× | 1 | Margin | -1.687504 | 2023-04-04 to 2023-10-04 | 7.180431 | 2023-09-20 to 2024-03-20 | 0
alpaca | 1× | 1 | Margin + defense | -1.687504 | 2023-04-04 to 2023-10-04 | 7.180431 | 2023-09-20 to 2024-03-20 | 0
alpaca | 1× | 1 | Both | -3.405918 | 2024-04-11 to 2024-10-11 | 10.367828 | 2023-10-18 to 2024-04-18 | 0
alpaca | 1× | 1 | Both + defense | -3.405918 | 2024-04-11 to 2024-10-11 | 10.367828 | 2023-10-18 to 2024-04-18 | 0
coinbase | 2× | 1 | Control | -3.542718 | 2023-04-04 to 2023-10-04 | 7.273817 | 2023-09-20 to 2024-03-20 | 0
coinbase | 2× | 1 | Trail | -4.586390 | 2023-04-04 to 2023-10-04 | 8.219198 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 1 | Margin | -2.357307 | 2023-04-04 to 2023-10-04 | 7.265141 | 2023-09-20 to 2024-03-20 | 0
coinbase | 2× | 1 | Margin + defense | -2.357307 | 2023-04-04 to 2023-10-04 | 7.265141 | 2023-09-20 to 2024-03-20 | 0
coinbase | 2× | 1 | Both | -3.400978 | 2023-04-04 to 2023-10-04 | 8.262013 | 2023-10-22 to 2024-04-22 | 0
coinbase | 2× | 1 | Both + defense | -3.400978 | 2023-04-04 to 2023-10-04 | 8.262013 | 2023-10-22 to 2024-04-22 | 0
alpaca | 2× | 1 | Control | -3.534426 | 2023-04-04 to 2023-10-04 | 7.271121 | 2023-09-20 to 2024-03-20 | 0
alpaca | 2× | 1 | Trail | -4.201476 | 2024-04-11 to 2024-10-11 | 10.362531 | 2023-10-18 to 2024-04-18 | 0
alpaca | 2× | 1 | Margin | -2.349015 | 2023-04-04 to 2023-10-04 | 7.262440 | 2023-09-20 to 2024-03-20 | 0
alpaca | 2× | 1 | Margin + defense | -2.349015 | 2023-04-04 to 2023-10-04 | 7.262440 | 2023-09-20 to 2024-03-20 | 0
alpaca | 2× | 1 | Both | -3.776955 | 2024-04-11 to 2024-10-11 | 10.468200 | 2023-10-18 to 2024-04-18 | 0
alpaca | 2× | 1 | Both + defense | -3.776955 | 2024-04-11 to 2024-10-11 | 10.468200 | 2023-10-18 to 2024-04-18 | 0
coinbase | 3× | 1 | Control | -4.177610 | 2023-04-04 to 2023-10-04 | 7.498079 | 2024-12-27 to 2025-06-27 | 0
coinbase | 3× | 1 | Trail | -5.217715 | 2023-04-04 to 2023-10-04 | 8.438254 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 1 | Margin | -3.006276 | 2023-04-04 to 2023-10-04 | 7.470816 | 2024-12-27 to 2025-06-27 | 0
coinbase | 3× | 1 | Margin + defense | -3.006276 | 2023-04-04 to 2023-10-04 | 7.470816 | 2024-12-27 to 2025-06-27 | 0
coinbase | 3× | 1 | Both | -4.046381 | 2023-04-04 to 2023-10-04 | 8.493064 | 2023-10-22 to 2024-04-22 | 0
coinbase | 3× | 1 | Both + defense | -4.046381 | 2023-04-04 to 2023-10-04 | 8.493064 | 2023-10-22 to 2024-04-22 | 0
alpaca | 3× | 1 | Control | -4.169346 | 2023-04-04 to 2023-10-04 | 7.350454 | 2024-12-27 to 2025-06-27 | 0
alpaca | 3× | 1 | Trail | -4.577433 | 2024-04-11 to 2024-10-11 | 10.435490 | 2023-10-18 to 2024-04-18 | 0
alpaca | 3× | 1 | Margin | -2.998012 | 2023-04-04 to 2023-10-04 | 7.345178 | 2023-09-20 to 2024-03-20 | 0
alpaca | 3× | 1 | Margin + defense | -2.998012 | 2023-04-04 to 2023-10-04 | 7.345178 | 2023-09-20 to 2024-03-20 | 0
alpaca | 3× | 1 | Both | -4.154479 | 2024-04-11 to 2024-10-11 | 10.569579 | 2023-10-18 to 2024-04-18 | 0
alpaca | 3× | 1 | Both + defense | -4.154479 | 2024-04-11 to 2024-10-11 | 10.569579 | 2023-10-18 to 2024-04-18 | 0

## Neighbor stability

Cross k of 2.4, 2.7, 3, 3.3 and 3.6 with margins of 4%, 4.5%, 5%, 5.5% and 6%. For each fallback mode exclude only the 3 / 5% center. Require DD below 15% and zero H/P before rounding. The joint count intersects the same parameter IDs across all 12 cases. No setting was selected.

Jointly stable with defense off **24/24**, with defense on **24/24**.

Venue | Cost | Lag | Stable off | Stable on | Worst DD % across all 66 | Over turnover limits
---|---:|---:|---:|---:|---:|---:
coinbase | 1× | 0 | 24/24 | 24/24 | 9.575712 | 0/66
alpaca | 1× | 0 | 24/24 | 24/24 | 11.610246 | 0/66
coinbase | 2× | 0 | 24/24 | 24/24 | 9.766954 | 0/66
alpaca | 2× | 0 | 24/24 | 24/24 | 11.792392 | 0/66
coinbase | 3× | 0 | 24/24 | 24/24 | 9.962238 | 0/66
alpaca | 3× | 0 | 24/24 | 24/24 | 11.976822 | 0/66
coinbase | 1× | 1 | 24/24 | 24/24 | 9.662374 | 0/66
alpaca | 1× | 1 | 24/24 | 24/24 | 12.854827 | 0/66
coinbase | 2× | 1 | 24/24 | 24/24 | 9.894432 | 0/66
alpaca | 2× | 1 | 24/24 | 24/24 | 13.091270 | 0/66
coinbase | 3× | 1 | 24/24 | 24/24 | 10.130461 | 0/66
alpaca | 3× | 1 | 24/24 | 24/24 | 13.329808 | 0/66

The JSON grid follows grid_indices. Each pair indexes k and funds, and the corresponding spot and funds turnover arrays. Null denotes the original rule. Multipliers are exact fractions. Fund settings are [margin in bp, defense enabled]. Window indices are zero-based.

## 2022 standalone ETF stress

Only the $225 ETF sleeve trades. The other $275 stays idle. Carry prior holdings and balances from the pinned history. Compare 2021-12-31 and 2022-12-31 marks with a local peak. The table reports **account net % / DD % / H / P** and ETF changes in the year.

Cost | Lag | Book | Net / DD / H / P | Changes
---:|---:|---|---|---:
1× | 0 | Control | 15.899594 / 14.381118 / 0 / 0 | 5
1× | 0 | Margin | 13.342463 / 14.092979 / 0 / 0 | 5
1× | 0 | Margin + defense | 13.552004 / 14.092979 / 0 / 0 | 5
2× | 0 | Control | 15.834496 / 14.435390 / 0 / 0 | 5
2× | 0 | Margin | 13.247556 / 14.128151 / 0 / 0 | 5
2× | 0 | Margin + defense | 13.416670 / 14.128151 / 0 / 0 | 5
3× | 0 | Control | 15.768831 / 14.490073 / 0 / 0 | 5
3× | 0 | Margin | 13.152144 / 14.163499 / 0 / 0 | 5
3× | 0 | Margin + defense | 13.280614 / 14.163499 / 0 / 0 | 5
1× | 1 | Control | 13.204453 / 14.339480 / 0 / 0 | 5
1× | 1 | Margin | 11.304982 / 14.353251 / 0 / 0 | 5
1× | 1 | Margin + defense | 12.195502 / 14.353251 / 0 / 0 | 5
2× | 1 | Control | 13.128364 / 14.395247 / 0 / 0 | 5
2× | 1 | Margin | 11.203742 / 14.389982 / 0 / 0 | 5
2× | 1 | Margin + defense | 12.054652 / 14.389982 / 0 / 0 | 5
3× | 1 | Control | 13.051606 / 14.451450 / 0 / 0 | 5
3× | 1 | Margin | 11.101955 / 14.426901 / 0 / 0 | 5
3× | 1 | Margin + defense | 11.913041 / 14.426901 / 0 / 0 | 5
