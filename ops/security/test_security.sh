#!/usr/bin/env bash
set -euo pipefail
unset GELT_APPROVED_VULN_DB
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
for file in ops/security/*.sh; do bash -n "$file"; done
bash ops/security/build_release.sh --dry-run --out "$tmp/release"
[[ ! -e $tmp/release ]]
if bash ops/security/build_release.sh --out "$tmp" >/dev/null 2>&1; then
    echo 'FAIL reused output directory' >&2
    exit 1
fi
echo 'PASS dry-run and output protection'

# Use a tiny local Git history. Negative fixtures enter the same archive
# scan as a real audit and must fail before any Go invocation.
mkdir -p "$tmp/fixture/ops"
cp -R ops/security "$tmp/fixture/ops/"
(
    # Drop linked-worktree overrides, inherited config and user hooks.
    for name in "${!GIT_@}"; do unset "$name"; done
    export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
    cd "$tmp/fixture"
    git init -q --template=''
    commit_fixture() {
        git add fixture.txt
        git -c core.hooksPath=/dev/null -c user.name=Fixture -c user.email=fixture@example.invalid \
            -c commit.gpgSign=false commit -qm fixture
    }
    reject() {
        commit_fixture
        local rc=0
        bash ops/security/audit.sh >"$tmp/result" 2>&1 || rc=$?
        [[ $rc == 1 ]]
        [[ $(tail -n +2 "$tmp/result") == "$1 \"fixture.txt\"" ]]
        [[ $(wc -l <"$tmp/result") == 2 ]]
        echo "PASS $1"
    }
    route=/v2/orders
    printf 'POST %s\n' "$route" >fixture.txt
    reject non-paper-order-post
    printf 'http.MethodPost, "https://example.invalid%s"\n' "$route" >fixture.txt
    reject non-paper-order-post
    printf 'token = "%040d"\n' 1 >fixture.txt
    reject secret-pattern
    printf 'POST https://paper-api.alpaca.markets%s\n' "$route" |
        python3 -IS ops/security/scan.py --fixture
)
bash ops/security/audit.sh

# A push without a before revision must not fall back to origin/master.
printf '{}\n' >"$tmp/push.json"
rc=0
GITHUB_ACTIONS=true GITHUB_EVENT_NAME=push GITHUB_EVENT_PATH="$(realpath "$tmp/push.json")" \
    bash ops/security/audit.sh >"$tmp/push-result" 2>&1 || rc=$?
[[ $rc == 1 ]]
grep -Fxq 'FAIL archcheck' "$tmp/push-result"
echo 'PASS missing push base rejected'
