---
ticket: FLEET-563
scope: offline static research inspection
schema: gelt.sandbox.review.v1
activation: false
---

# Companion research review

## Files and use

- `research/sandbox/__init__.py` bounds local traversal and parses inert source.
- `research/sandbox/review.py` records AST observations and rule hints.
- `research/sandbox/__main__.py` validates arguments and publishes the report.
- `research/sandbox/test_sandbox.py` exercises the in-process CLI and review.
- `docs/specs/FLEET-563.md` documents scope, limits and evidence.

From the trusted checkout root, use a separate static companion directory.
Keep it off the interpreter search path. Choose a trusted external report
location. No download, installation or companion import is required.

```sh
python3 -m research.sandbox --root "$companion" --trace-sha256 "$digest" --as-of 2026-01-02T00:00:00Z --out "$scratch/report.json"
python3 -m unittest discover -s research/sandbox
```

Supply the lowercase SHA-256 of the exact intake/evals JSONL record bytes,
including the original line ending if present, as used by corpus.advance.
The caller owns this association. No claim result or paper identity is
inferred from a digest. Supply UTC seconds with a literal Z. Identical
inputs and arguments on the same interpreter produce identical sorted
JSON via the lake encoder and atomic writer. Each file has a relative
path and SHA-256 of its original bytes. Lines and notebook cell positions
are one-based. A null location indicates a file-wide observation.

## Boundaries

The Linux walker opens directories by descriptor without following links.
Reject symbolic links, multiply linked files and special files. Use a
stable input tree. Concurrent mutation, mount isolation and OS resource
enforcement remain outside this tool. Limits are 512 directory entries,
12 nested directories, 256 KiB per source and 2 MiB aggregate source,
256 cells per notebook and 100,000 AST nodes across the review. Before
AST construction, limit bracket depth to 64 and token span between logical
newlines to 512. Decode UTF-8 with optional BOM and pass text to ast.parse.
Only .py files and .ipynb code cells are parsed. Ignore notebook output,
raw cells and markdown. Never run target code or inspect its runtime state.

Exit 0 means the selected code units parsed. Exit 1 writes an incomplete
report for empty coverage, malformed documents or unparsed code, including
unsupported notebook magics and excessive expressions. Exit 2 rejects
invalid arguments, unsafe filesystem entries, I/O errors or scan-wide
limits. Discard prior reports on rejection. Findings do not affect exit
status. A complete scan does not establish safety or claim validity.

## Interpretation

The review follows lexical order within files and stored cell order within
notebooks. It records negative shifts, negative indices, additive slice
bounds and possible full-sample fitting or reductions before recognized
split calls. Preprocessing nested in a split argument precedes that split,
including across multiple lines. Assigned names and call keywords indicate possible cost
assumptions. Missing fee and slippage findings cover the entire file.
A supplied value may be zero or unused. Short positions, exposure words,
grid loops and direct call names are syntactic leads. Common import aliases
are recognized. Comments are ignored. No dataflow, execution order, scope
or dynamic dispatch is proved. Ordinary reductions and indexing can raise
false positives. Indirect calls and arbitrary computed constants can evade
these heuristics.

Hints pair observed positive literal or named windows with candidate vote
kinds from pkg/rules/v4.go and v5.go. For example, a rolling window may
supply one SMA leg. RSI14 requires a 14-bar window. ATR periods 7 through
72 can inform hourly ATR breakouts. Null means no corresponding hint.
Cadence, companion windows, thresholds and actual semantics need separate
review. No compilable packet or automated selection is implied.

## Evidence

Six offline tests passed on Python 3.12.14 and 3.14.4. A harmless marker
statement in a script and notebook remained inert across repeated CLI
calls with byte-identical output. Additional cases cover trace line endings,
location reporting, research patterns, malformed and oversized sources,
deep expressions, links and a FIFO. No live repository, external source,
claim reproduction, Go execution or trading behavior was tested.
