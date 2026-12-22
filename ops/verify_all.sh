#!/usr/bin/env bash
# FLEET-572. Run from the checkout root, outside any existing heavy-test lock.
set -euo pipefail

case "${1:-}" in
    '') dry=0 ;;
    --dry-run) dry=1 ;;
    *) echo "usage: ops/verify_all.sh [--dry-run]" >&2; exit 2 ;;
esac
[[ $# -le 1 && -f scripts/diff_guard.py && -f go.mod ]] || exit 2
start=$SECONDS
failed=0
rows=()

# Fail closed before starting a check. Linux libseccomp applies to the whole
# process tree, including tools launched by unittest and the wiring guard.
offline() {
    env -i PATH="$PATH" HOME="$work" TMPDIR="$work" DB_PATH="$work/test.db" LANG=C.UTF-8 \
        GOCACHE="${GOCACHE:-$HOME/.cache/go-build}" \
        GOMODCACHE="${GOMODCACHE:-${GOPATH%%:*}/pkg/mod}" \
        GOFLAGS=-buildvcs=false GOTMPDIR="$GOTMPDIR" GOMAXPROCS=2 \
        GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
        GOVCS='*:off' GIT_ALLOW_PROTOCOL='' GIT_NO_LAZY_FETCH=1 \
        GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
        PYTHONDONTWRITEBYTECODE=1 PYTHONNOUSERSITE=1 \
        python3 -IS -c '
import ctypes as c, errno, os, sys
lib = c.CDLL("libseccomp.so.2")
lib.seccomp_init.restype = c.c_void_p
ctx = c.c_void_p(lib.seccomp_init(0x7fff0000))  # SCMP_ACT_ALLOW
if not ctx:
    sys.exit("cannot initialize offline filter")
for name in (b"socket", b"connect", b"bind", b"listen", b"io_uring_setup"):
    nr = lib.seccomp_syscall_resolve_name(name)
    if nr < 0 or lib.seccomp_rule_add(ctx, 0x50000 | errno.EPERM, nr, 0):
        sys.exit("cannot configure offline filter")
if lib.seccomp_load(ctx):
    sys.exit("cannot load offline filter")
os.execvp(sys.argv[1], sys.argv[1:])
' "$@"
}

check() {
    local name=$1 before=$SECONDS state
    shift
    if (( dry )); then
        printf 'PLAN %s ' "$name"
        printf '%q ' "$@"
        echo
        state=SKIP
    elif offline "$@"; then
        state=PASS
    else
        state=FAIL
        failed=1
    fi
    rows+=("$(printf '%-33s %-5s %4ds' "$name" "$state" "$((SECONDS-before))")")
}

skip() {
    rows+=("$(printf '%-33s SKIP  %s' "$1" "$2")")
}

if (( ! dry )); then
    exec 9>>/tmp/zack-gelt-heavy-tests.lock
    flock -n 9 || { echo 'Heavy-test lock busy. Run outside any enclosing lock.' >&2; exit 1; }
    GOTMPDIR="${GOTMPDIR:-$HOME/.cache/gotmp}"
    GOPATH="${GOPATH:-$HOME/go}"
    mkdir -p "$GOTMPDIR"
    # Shadow E2E expects its sync-heavy fixture journals on system temp.
    # Only compiler scratch belongs on disk (GOTMPDIR).
    work=$(mktemp -d /tmp/verify-all.XXXXXXXX)
    trap 'rm -rf -- "$work"' EXIT
fi

# diff_guard computes the merge base internally. Require the local tracking ref.
check diff_guard bash -euc '
    base=$(git merge-base refs/remotes/origin/master HEAD)
    python3 -S scripts/diff_guard.py "$base" HEAD
'

go_test=(go test -mod=readonly -p 2 -count=1)
for package in test/shadow_e2e internal/money pkg/notify pkg/risk pkg/portfolio \
               internal/accounting internal/metrics pkg/server test/archcheck; do
    case "$package" in
        pkg/notify)
            skip 'notify HTTP fixtures' 'four loopback tests'
            check "$package" "${go_test[@]}" -skip '^(TestSendPromotionAlert|TestSendDemotionAlert|TestWebhookDispatcher_Delivery|TestWebhookDispatcher_Timeout)$' "./$package" ;;
        pkg/risk)
            # Even -run would start risk_test.go's unconditional HTTP server.
            skip 'risk_test.go' 'loopback init'
            files=()
            for file in pkg/risk/*.go; do
                if [[ $file != pkg/risk/risk_test.go ]]; then files+=("$file"); fi
            done
            check "$package" "${go_test[@]}" "${files[@]}" ;;
        pkg/server)
            skip TestCobaltOpsStream 'loopback HTTP'
            check "$package" "${go_test[@]}" -skip '^TestCobaltOpsStream$' "./$package" ;;
        test/archcheck)
            if [[ -d test/archcheck ]]; then
                check "$package" "${go_test[@]}" "./$package"
            else
                skip "$package" 'directory absent'
            fi ;;
        *) check "$package" "${go_test[@]}" "./$package" ;;
    esac
done
if [[ ! -x /opt/google/chrome/chrome || ! -d tests/research-browser/node_modules/@playwright/test ]] || ! command -v node >/dev/null; then
    skip Playwright 'Chrome, Node or local Playwright absent'
else
    # Exercise the embedded dashboard contract without a server, scripts or subresources.
    check Playwright node - <<'JS'
const { chromium } = require("./tests/research-browser/node_modules/@playwright/test");
const { readFileSync } = require("node:fs");
const assert = require("node:assert/strict");
(async () => {
    const browser = await chromium.launch({channel: "chrome", chromiumSandbox: true});
    try {
        const page = await browser.newPage({javaScriptEnabled: false, offline: true, serviceWorkers: "block"});
        await page.route("**/*", route => route.abort());
        for (const theme of ["blueprint", "cyberpunk", "glass", "retro"]) {
            const html = readFileSync(`pkg/server/web/theme_${theme}.html`, "utf8");
            await page.setContent(html);
            for (const id of ["broker-status", "buying-power", "latency", "vix-level",
                              "regime-status", "daily-cap", "shadow-pnl", "shadow-winrate"]) {
                assert.equal(await page.locator("#" + id).count(), 1, theme + " " + id);
            }
        }
    } finally {
        await browser.close();
    }
})().catch(error => { console.error(error); process.exitCode = 1; });
JS
fi

for suite in datalake intake paper2agent stats corpus evals monitor stress rotation sandbox campaigns; do
    case "$suite" in
        intake)
            skip test_batch.Feeds.test_loopback 'loopback HTTP'
            check research/intake python3 -S - <<'PY'
import unittest
suite = unittest.defaultTestLoader.discover("research/intake")
def offline_cases(items):
    for item in items:
        if isinstance(item, unittest.TestSuite):
            yield from offline_cases(item)
        elif item.id() != "test_batch.Feeds.test_loopback":
            yield item
result = unittest.TextTestRunner().run(unittest.TestSuite(offline_cases(suite)))
raise SystemExit(not (result.testsRun and result.wasSuccessful()))
PY
            ;;
        paper2agent)
            skip 'paper2agent pytest' 'scientific dependencies outside stdlib'
            check research/paper2agent python3 -S - <<'PY'
import json, unittest
from research.paper2agent import delivery
class Package(unittest.TestCase):
    def test_pinned_delivery(self):
        files = delivery.source_files()
        self.assertEqual(set(files), set(delivery.FILES))
        for name in files:
            if name.startswith("artifacts/"):
                self.assertIsInstance(json.loads(files[name]), dict)
unittest.main()
PY
            ;;
        *) check "research/$suite" python3 -S -m unittest discover -s "research/$suite" ;;
    esac
done
printf '\n%-33s %-5s %s\n' CHECK STATE TIME/REASON
printf '%s\n' "${rows[@]}"
printf 'Elapsed %ds\n' "$((SECONDS-start))"
exit "$failed"
