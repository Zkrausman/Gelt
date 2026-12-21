# Server rendering

Keep offline reports read-only. Accept report paths from explicit startup
configuration only. Bound reads and return sanitized errors.
Treat missing metrics as unavailable and preserve explicit zeroes.

## Gelt#327

Format exact big.Rat strings server-side or safely in JS. Never pass raw
"50/3" fractions to Number() or parseFloat() (the -$NaN bug).
Exercise nonterminating ratios in rendered-page tests, including chart
coordinates and negative values.
