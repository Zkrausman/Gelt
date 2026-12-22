# Shared by the public scripts. Run from the checkout root.
set -euo pipefail
umask 077
export LC_ALL=C TZ=UTC GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
export GOENV=off GOWORK=off GONOPROXY=none GOVCS='*:off' GIT_NO_LAZY_FETCH=1
export GOFLAGS='-mod=readonly -buildvcs=false' GOMAXPROCS=2 CGO_ENABLED=0
unset GITHUB_ACTIONS
[[ $(git rev-parse --show-toplevel) == "$PWD" ]] || exit 2
revision=$(git rev-parse --verify HEAD)
scripts=$PWD/ops/security
scratch=$(realpath "$(mktemp -d)")
trap 'rm -rf -- "$scratch"' EXIT
snapshot() {
    export GIT_DIR="$(git rev-parse --absolute-git-dir)"
    mkdir "$scratch/src"
    git archive "$revision" | tar -xf - -C "$scratch/src"
    cd "$scratch/src"
    export GIT_WORK_TREE=$PWD
    # Never follow links out of the committed snapshot.
    if [[ -n $(find . -type l -print -quit) ]]; then
        echo 'ERROR snapshot-symlink' >&2
        exit 1
    fi
}
