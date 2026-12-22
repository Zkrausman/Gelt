#!/usr/bin/env bash
set -euo pipefail
dry=false
dest=
while (($#)); do
    case "$1" in
        --dry-run) dry=true ;;
        --out) [[ $# -ge 2 && -n $2 && -z $dest ]] || exit 2; dest=$2; shift ;;
        *) echo 'usage: build_release.sh [--dry-run] [--out NEW_DIRECTORY]' >&2; exit 2 ;;
    esac
    shift
done
source ops/security/common.sh
commands=(gelt-attended gelt-books-fixture gelt-btc-paper gelt-execsim gelt-lifecycle gelt-openai-costs gelt-qualify gelt-shadow-fleet)
if "$dry"; then
    printf 'DRY-RUN %s -> %s\n' "$revision" "${dest:-new temporary directory}"
    printf '%s\n' "${commands[@]}" modules.tsv SHA256SUMS
    exit 0
fi
if [[ -n $dest ]]; then
    mkdir -- "$dest"
    dest=$(realpath -- "$dest")
else
    dest=$(mktemp -d)
fi
printf 'Output %s\n' "$dest"
snapshot
for name in "${commands[@]}"; do
    tags=()
    case "$name" in
        gelt-btc-paper) tags=(-tags=gelt_btc_paper) ;;
        gelt-openai-costs) tags=(-tags=gelt_openai_costs) ;;
    esac
    go build -p 2 -trimpath -buildvcs=false "${tags[@]}" -o "$dest/$name" "./cmd/$name"
done
python3 -IS "$scripts/manifest.py" "$revision" > "$dest/modules.tsv"
cd "$dest"
sha256sum "${commands[@]}" modules.tsv > SHA256SUMS
