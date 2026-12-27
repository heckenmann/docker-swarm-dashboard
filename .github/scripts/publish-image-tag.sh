#!/usr/bin/env bash
# Select a safe image tag and advance latest only to a newer stable release.
set -euo pipefail

stable() {
  [[ "$1" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]
}

select_tag() {
  local event=$1 ref=$2 tag="build-${GITHUB_RUN_ID}" publish=false promote=false candidate
  if [[ "$event" == push || "$event" == workflow_dispatch ]]; then
    if [[ "$ref" == refs/heads/master ]]; then
      tag=master
      publish=true
    elif [[ "$ref" == refs/tags/* ]]; then
      candidate=${ref#refs/tags/}
      # Leave room for the architecture suffix and reserve rolling/architecture tags.
      if [[ "$candidate" =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,121}$ &&
            "$candidate" == *.*.* && "$candidate" != *-amd64 && "$candidate" != *-arm64 ]]; then
        tag=$candidate
        publish=true
        if [[ "$event" == push ]] && stable "$tag"; then
          promote=true
        fi
      fi
    fi
  fi
  printf 'tag=%s\npublish=%s\npromote=%s\n' "$tag" "$publish" "$promote"
}

fail() {
  echo "::error::$*" >&2
  exit 1
}

check_cutover() {
  local legacy state status count
  # The old workflow ID is specific to the production package's repository.
  [[ "$GITHUB_REPOSITORY" == heckenmann/docker-swarm-dashboard ]] || return 0
  legacy="repos/$GITHUB_REPOSITORY/actions/workflows/18021285"
  state=$(gh api "$legacy" --jq .state) || fail "Cannot verify the original publisher."
  [[ "$state" == disabled_manually ]] ||
    fail "Disable the legacy Docker publisher (workflow ID 18021285) before publishing."
  # Disabling prevents reruns, but does not stop jobs that were already admitted.
  for status in requested queued waiting pending in_progress; do
    count=$(gh api --method GET "$legacy/runs" -f status="$status" -F per_page=1 --jq .total_count) ||
      fail "Cannot verify whether the legacy publisher is idle."
    [[ "$count" == 0 ]] || fail "Wait for legacy Docker publish runs to finish or be cancelled."
  done
}

image_version() {
  local image=$1 arch label version found=
  # Older indexes lack a version annotation. Their real Linux images have it
  # in their config labels, with the existing architecture-specific suffix.
  for arch in amd64 arm64; do
    label=$(regctl image inspect "$image" --platform "linux/$arch" |
      jq -er --arg arch "$arch" 'select(.os == "linux" and .architecture == $arch) | .config.Labels["org.opencontainers.image.version"]') || return 1
    [[ "$label" == *-"$arch" ]] || return 1
    version=${label%-"$arch"}
    stable "$version" && [[ -z "$found" || "$found" == "$version" ]] || return 1
    found=$version
  done
  printf '%s\n' "$found"
}

promote_latest() {
  local image=$1 tag=$2 digest current current_version
  [[ "$GITHUB_EVENT_NAME" == push && "$GITHUB_REF" == "refs/tags/$tag" ]] &&
    stable "$tag" || fail "Only a stable tag push may promote latest."

  # Resolve once, then read and copy by digest under the shared GHCR lock.
  digest=$(regctl image digest "$image:$tag") || fail "Cannot resolve the versioned image."
  [[ "$(image_version "$image@$digest")" == "$tag" ]] ||
    fail "The versioned image must contain both Linux architectures for this release."

  # Missing or unreadable latest is not a blank slate. Never publish blindly.
  current=$(regctl image digest "$image:latest") || fail "Cannot resolve latest; leaving it unchanged."
  current_version=$(image_version "$image@$current") ||
    fail "Cannot verify the version of latest; leaving it unchanged."
  if [[ "$tag" == "$current_version" ||
        "$(printf '%s\n' "$tag" "$current_version" | LC_ALL=C sort -V | tail -n 1)" == "$current_version" ]]; then
    echo "Keeping latest at $current_version (candidate: $tag)."
    return
  fi
  # Outside writers do not take the Actions lock. Detect drift before writing
  # and verify the resulting digest. GHCR does not provide an atomic tag CAS.
  [[ "$(regctl image digest "$image:latest")" == "$current" ]] ||
    fail "latest changed during validation; leaving it unchanged."
  regctl image copy "$image@$digest" "$image:latest"
  [[ "$(regctl image digest "$image:latest")" == "$digest" ]] ||
    fail "latest does not point to the promoted version; check for another writer."
}

case "$1" in
  select) select_tag "$GITHUB_EVENT_NAME" "$GITHUB_REF" ;;
  check-cutover) check_cutover ;;
  promote) promote_latest "$2" "$3" ;;
  *) fail "Usage: $0 select | check-cutover | promote IMAGE VERSION" ;;
esac
