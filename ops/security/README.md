# FLEET-569 · Offline release and policy checks

Run from the Linux checkout root with Bash, Git, tar, Python 3, GNU coreutils,
local Go 1.26 and cached dependencies. Use a trusted clean checkout with an
up-to-date local origin/master and enough history for the architecture test.
The scripts use the installed Go on PATH, disable workspace and user Go
settings, disable downloads and checksum lookups, and run with two workers.
Install dependencies separately. No credentials or remote services are needed.

```sh
bash ops/security/build_release.sh --dry-run
bash ops/security/build_release.sh --out /tmp/new-gelt-release
(cd /tmp/new-gelt-release && sha256sum -c SHA256SUMS)
bash ops/security/audit.sh
bash ops/security/test_security.sh
```

## Behavior

- `common.sh` extracts committed HEAD to a private temporary directory.
  Symlink-containing snapshots are rejected. Uncommitted files are outside
  the scope of the build and scan. The running scripts themselves come
  from the checkout. No build invokes the resulting binaries.
- `build_release.sh` requires a new output directory and creates a unique
  temporary one when omitted. Dry run prints the plan without creating a
  release directory. It builds eight Linux commands with CGO disabled,
  trimpath and VCS stamping disabled. Only the two opt-in tools receive
  their respective build tags. Compare SHA256SUMS between runs with the
  same commit, toolchain, cache contents, platform and CPU target. Failed
  builds may leave partial output. Require a successful exit and verify
  checksums before use. Checksums do not authenticate a publisher.
- `manifest.py` uses the full Go module graph and the command dependency
  closure. modules.tsv records the project revision, graph-only modules
  and SHA-256 fingerprints of root LICENSE* files for used dependencies.
  Missing linked-module license files fail the build. This inventory does
  not classify terms or establish redistribution rights.
- `audit.sh` runs `scan.py` over committed regular file bytes, then runs
  the installed architecture tests against the same snapshot. The scan
  reports only rule IDs and paths. It recognizes common key prefixes,
  private key headers, long quoted credential assignments and direct
  order POST literals including Go method/path pairs. Exact Paper URLs,
  the Paper adapter's relative method/path pair and BTC Paper mock
  transport strings are permitted. Text checks can miss computed data,
  aliases and indirect flows or flag examples. Retain all CI and review gates.
- Optional govulncheck requires an installed binary and an already approved
  offline database. Set GELT_APPROVED_VULN_DB only to that absolute local
  directory. Without either prerequisite the script reports SKIP. No
  default online database is consulted. No coverage is claimed on SKIP.
- `test_security.sh` builds disposable local Git fixtures, checks
  sanitized negative results, exercises dry run and existing-directory
  rejection, and runs the audit of HEAD. It unsets the optional DB input.
  Serialize heavy invocations with `flock /tmp/zack-gelt-heavy-tests.lock`
  at the caller only.

Exit 0 means all required steps passed. Exit 1 indicates policy rejection
or check failure. Invalid arguments exit 2. Other tool errors may propagate
their own nonzero codes.

## Observed Linux evidence

At base d3b0a6d with Go 1.26.12, two separate builds produced identical
SHA256SUMS for eight binaries and modules.tsv. The manifest contained
44 dependencies, including 30 graph-only modules. The negative fixtures
reported non-paper-order-post twice and secret-pattern once. Committed
source passed static policy and archcheck. Optional govulncheck reported
SKIP. These results cover local offline artifacts only.

## GitHub event context

Review of `b6efcf6` found that clearing GITHUB_ACTIONS could compare an
updated master to itself. The audit now preserves the event environment
so archcheck uses the push event's before revision or both PR merge
parents. The harness requires a synthetic push missing its before revision
to fail at archcheck after the normal audit succeeds.
