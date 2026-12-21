# FLEET-555 offline findings

## Exact journal values and display

One functional mismatch with the requested slash-free output. For the exact
quotient of 50 and 3, `Decimal.String()` returns `50/3` and
`Decimal.MarshalJSON()` returns the quoted JSON string `"50/3"`.
This is the documented journal representation for a recurring quotient.
A finite decimal cannot preserve that value exactly. Rounding the journal to
16.67 would change the result of multiplying back by three to 50.01.

The suite checks canonical decimal text and unquoted numeric JSON for
terminating values, exact recovery of recurring values without requiring a slash,
and separate decimal display via `Fixed(2)` (16.67 here). The blanket
slash-free String and JSON criterion remains unmet. Keep rounding at the
display boundary. No production or journal format changes were made.

## Replay coverage

`pkg/server` exports neither the receiver type of `replayAmount.Display`
nor an in-process handler that exposes it. The existing package-local
`TestCobalt` checks that the rendered page contains 16.67 and excludes 50/3.
The direct renderer cases `-50/3`, `0/1`, `1/0`, a 600-byte string and
`999999999999999999999999/3` remain unverified. Feeding those strings to
the money parser does not establish how the renderer handles them.
