#!/usr/bin/env bash
# Exercise the release entry point against a disposable fake registry.
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/publish-image-tag.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export PATH="$tmp:$PATH" STORE="$tmp/registry" GITHUB_RUN_ID=123 GITHUB_REPOSITORY=example/fork
mkdir "$STORE"
image=example.invalid/dashboard

# Mock only regctl; actual selection, validation and comparison run unchanged.
cat >"$tmp/regctl" <<'STUB'
#!/usr/bin/env bash
# Stand in for registry reads and persist the tag only when a copy is requested.
set -euo pipefail
case "$1 $2" in
  'image digest')
    tag=${3##*:}
    if [[ "$tag" == latest ]]; then
      if [[ -e "$STORE/drift" ]]; then
        rm "$STORE/drift"
        printf '%s\n' 1.12.0 >"$STORE/latest"
      fi
      cat "$STORE/latest"
    else
      echo "$tag"
    fi
    ;;
  'image inspect')
    version=${3##*@}
    arch=${5#linux/}
    [[ "$version/$arch" != "${UNAVAILABLE:-}" ]] || exit 1
    if [[ "$version/$arch" == "${MISMATCH:-}" ]]; then version=0.0.0; fi
    if [[ "$version/$arch" == "${DRIFT_ON_INSPECT:-}" ]]; then touch "$STORE/drift"; fi
    jq -nc --arg arch "$arch" --arg version "$version-$arch" \
      '{os:"linux", architecture:$arch, config:{Labels:{"org.opencontainers.image.version":$version}}}'
    ;;
  'image copy')
    [[ "$4" == example.invalid/dashboard:latest ]]
    printf '%s\n' "${3##*@}" >"$STORE/latest"
    echo copy >>"$STORE/writes"
    if [[ -n "${DRIFT_AFTER_COPY:-}" ]]; then touch "$STORE/drift"; fi
    ;;
  *) exit 2 ;;
esac
STUB
chmod +x "$tmp/regctl"

select_case() {
  local actual
  actual=$(GITHUB_EVENT_NAME=$1 GITHUB_REF=$2 bash "$script" plan)
  [[ "$actual" == "$(printf 'tag=%s\npublish=%s\npromote=%s' "$3" "$4" "$5")" ]] ||
    { echo "Wrong publication plan for $1 $2" >&2; exit 1; }
}

select_case push refs/tags/1.2.3 1.2.3 true true
select_case push refs/tags/0.0.0 0.0.0 true true
select_case push refs/tags/1.2.3-rc.1 1.2.3-rc.1 true false
select_case push refs/tags/01.2.3 01.2.3 true false
select_case push refs/tags/1.2.x 1.2.x true false
select_case push refs/tags/v1.2.3 v1.2.3 true false
select_case push refs/tags/1.2.3+build build-123 false false
select_case push refs/tags/1.2.3-amd64 build-123 false false
select_case push refs/tags/1.2.3-arm64 build-123 false false
select_case push refs/tags/latest build-123 false false
select_case push refs/tags/foo/1.2.3 build-123 false false
select_case push refs/heads/master master true false
select_case workflow_dispatch refs/heads/master master true false
select_case workflow_dispatch refs/heads/latest build-123 false false
select_case workflow_dispatch refs/tags/1.2.3 1.2.3 true false
select_case pull_request refs/pull/42/merge build-123 false false

promote() {
  GITHUB_EVENT_NAME=push GITHUB_REF="refs/tags/$1" bash "$script" promote "$image" "$1"
}

expect_blocked() {
  if "$@" >"$tmp/rejection" 2>&1; then
    echo "Expected promotion to be rejected" >&2
    exit 1
  fi
  grep -q '^::error::' "$tmp/rejection"
}

reset_latest() {
  printf '%s\n' "$1" >"$STORE/latest"
  : >"$STORE/writes"
}

# The shared Actions lock serializes overlapping releases. Neither possible
# completion order (nor rerunning the old version) can regress latest.
reset_latest 1.9.9
promote 1.9.10
promote 1.10.0
[[ "$(cat "$STORE/latest")" == 1.10.0 && "$(wc -l <"$STORE/writes")" == 2 ]]
reset_latest 1.9.9
promote 1.10.0
promote 1.9.10
promote 1.10.0
[[ "$(cat "$STORE/latest")" == 1.10.0 && "$(wc -l <"$STORE/writes")" == 1 ]]

# Bad/missing metadata and incomplete indexes fail closed, not as first releases.
reset_latest 1.10.0
expect_blocked promote 1.11.0-rc.1
expect_blocked promote 1.11.invalid
expect_blocked env GITHUB_EVENT_NAME=workflow_dispatch GITHUB_REF=refs/tags/1.11.0 bash "$script" promote "$image" 1.11.0
expect_blocked env GITHUB_EVENT_NAME=push GITHUB_REF=refs/heads/master bash "$script" promote "$image" 1.11.0
expect_blocked env GITHUB_EVENT_NAME=pull_request GITHUB_REF=refs/pull/42/merge bash "$script" promote "$image" 1.11.0
UNAVAILABLE=1.11.0/arm64 expect_blocked promote 1.11.0
UNAVAILABLE=1.10.0/amd64 expect_blocked promote 1.11.0
MISMATCH=1.11.0/amd64 expect_blocked promote 1.11.0
MISMATCH=1.10.0/arm64 expect_blocked promote 1.11.0
[[ "$(cat "$STORE/latest")" == 1.10.0 && ! -s "$STORE/writes" ]]
rm "$STORE/latest"
expect_blocked promote 1.11.0
[[ ! -e "$STORE/latest" && ! -s "$STORE/writes" ]]
# A competing writer between validation and promotion must not be overwritten.
reset_latest 1.10.0
DRIFT_ON_INSPECT=1.10.0/arm64 expect_blocked promote 1.11.0
[[ "$(cat "$STORE/latest")" == 1.12.0 && ! -s "$STORE/writes" ]]
reset_latest 1.10.0
DRIFT_AFTER_COPY=true expect_blocked promote 1.11.0
[[ "$(cat "$STORE/latest")" == 1.12.0 && "$(wc -l <"$STORE/writes")" == 1 ]]

# GitHub state must explicitly confirm that the original ID is disabled and idle.
cat >"$tmp/gh" <<'STUB'
#!/usr/bin/env bash
# Emulate the read-only workflow state and active runs API.
set -euo pipefail
legacy=repos/heckenmann/docker-swarm-dashboard/actions/workflows/18021285
[[ -z "${GH_FAIL:-}" ]] || exit 1
if [[ "$*" == "api $legacy --jq .state" ]]; then
  echo "${LEGACY_STATE:-disabled_manually}"
elif [[ "$*" == "api --method GET $legacy/runs -f status="*' -F per_page=1 --jq .total_count' ]]; then
  if [[ "$*" == *"status=${LEGACY_BUSY:-none} "* ]]; then echo 1; else echo 0; fi
else
  exit 2
fi
STUB
chmod +x "$tmp/gh"
export GITHUB_REPOSITORY=heckenmann/docker-swarm-dashboard GITHUB_EVENT_NAME=push GITHUB_REF=refs/tags/1.11.0
bash "$script" plan >/dev/null
LEGACY_STATE=active expect_blocked bash "$script" plan
LEGACY_STATE=disabled_inactivity expect_blocked bash "$script" plan
LEGACY_BUSY=in_progress expect_blocked bash "$script" plan
LEGACY_BUSY=queued expect_blocked bash "$script" plan
GH_FAIL=true expect_blocked bash "$script" plan
GITHUB_REPOSITORY=example/fork GH_FAIL=true bash "$script" plan >/dev/null
GITHUB_EVENT_NAME=pull_request GH_FAIL=true bash "$script" plan >/dev/null
echo 'Release publication policy tests passed.'
