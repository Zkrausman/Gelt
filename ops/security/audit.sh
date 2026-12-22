#!/usr/bin/env bash
set -euo pipefail
[[ $# == 0 ]] || exit 2
source ops/security/common.sh
snapshot
echo "Committed source $revision"
git archive "$revision" | python3 -IS "$scripts/scan.py" --archive
echo 'PASS static policy'
if ! go test -p 2 -count=1 ./test/archcheck/... >"$scratch/archcheck" 2>&1; then
    echo 'FAIL archcheck' >&2
    exit 1
fi
echo 'PASS archcheck'
if ! command -v govulncheck >/dev/null; then
    echo 'SKIP govulncheck (binary unavailable)'
elif [[ -z ${GELT_APPROVED_VULN_DB:-} ]]; then
    echo 'SKIP govulncheck (no approved local database)'
else
    [[ $GELT_APPROVED_VULN_DB == /* && -d $GELT_APPROVED_VULN_DB ]] || exit 2
    if ! govulncheck -db "file://$GELT_APPROVED_VULN_DB" ./... >"$scratch/vuln" 2>&1; then
        echo 'FAIL govulncheck' >&2
        exit 1
    fi
    echo 'PASS govulncheck'
fi
