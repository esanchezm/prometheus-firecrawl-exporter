#!/usr/bin/env bash
# Release steps that inspect existing state before changing it. See docs/releasing.md.
#
#   release.sh validate TAG                  Print version and prerelease (no network)
#   release.sh state TAG COMMIT              Print whether to build, and any recorded digest
#   release.sh assets TAG COMMIT [MANIFEST]  Download and verify the release assets, print the
#                                            SHA-256 of checksums.txt or require the given one
#   release.sh image TAG COMMIT DIGEST       Check platforms, version and revision of an image index
#   release.sh promote TAG COMMIT DIGEST MANIFEST
#                                            Tag the image, publish the draft, update latest
#
# Needs GITHUB_REPOSITORY, IMAGE, gh, crane, jq and go. Run it from a checkout of the tag.
set -euo pipefail
shopt -s inherit_errexit
export LC_ALL=C

project=prometheus-firecrawl-exporter
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

log() { echo "$*" >&2; }
die() { log "error: $*"; exit 1; }

number='(0|[1-9][0-9]*)'
identifier='(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)'
stable_pattern="^v$number\.$number\.$number\$"
tag_pattern="^v$number\.$number\.$number(-$identifier(\.$identifier)*)?\$"

validate() {
  [[ $1 =~ $tag_pattern ]] || die "unsupported tag, expected vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-PRERELEASE"
  ((${#1} <= 128)) || die "tag exceeds the 128 characters allowed for container tags"
}

is_stable() { [[ $1 =~ $stable_pattern ]]; }

archive_name() { echo "${project}_$1_linux_$2.tar.gz"; }

check_commit() {
  local actual
  actual=$(gh api "repos/$GITHUB_REPOSITORY/commits/refs/tags/$1" --jq .sha)
  [[ $actual == "$2" ]] || die "tag $1 points to $actual, expected $2"
}

# Includes drafts, which GitHub only shows to tokens with write access.
releases() { gh api --paginate --slurp "repos/$GITHUB_REPOSITORY/releases" | jq 'add // []'; }

# Prints the release for a tag, or nothing if there is none.
find_release() {
  local all
  all=$(releases)
  jq -ce --arg tag "$1" 'map(select(.tag_name == $tag)) | if length > 1 then error("several releases use this tag") else true end' <<<"$all" >/dev/null ||
    die "expected at most one release for $1"
  jq -c --arg tag "$1" '.[] | select(.tag_name == $tag)' <<<"$all"
}

has_asset() { jq -e --arg name "$2" 'any(.assets[]; .name == $name and .state == "uploaded")' <<<"$1" >/dev/null; }

# An interrupted upload leaves an empty asset that blocks its name until it is deleted.
remove_incomplete() {
  local ids id
  ids=$(jq -r --arg name "$2" '.assets[] | select(.name == $name and .state != "uploaded") | .id' <<<"$1")
  for id in $ids; do
    log "Deleting incomplete asset $2"
    gh api -X DELETE "repos/$GITHUB_REPOSITORY/releases/assets/$id"
  done
}

# Prints the digest stored with a release after checking what it belongs to.
recorded_digest() {
  local tag=$1 commit=$2 release=$3
  has_asset "$release" image.json || return 0
  gh release download "$tag" -R "$GITHUB_REPOSITORY" -p image.json -D "$work" --clobber
  jq -e --arg tag "$tag" --arg commit "$commit" --arg image "$IMAGE" \
    '.tag == $tag and .commit == $commit and .image == $image' "$work/image.json" >/dev/null ||
    die "image.json belongs to another tag, commit or image repository"
  jq -r '.digest' "$work/image.json"
}

state() {
  local tag=$1 commit=$2 release version digest complete=true name
  check_commit "$tag" "$commit"
  release=$(find_release "$tag")
  if [[ -z $release ]]; then
    echo build=true
    echo digest=
    return
  fi
  version=${tag#v}
  for name in checksums.txt "$(archive_name "$version" amd64)" "$(archive_name "$version" arm64)"; do
    has_asset "$release" "$name" || complete=false
  done
  digest=$(recorded_digest "$tag" "$commit" "$release")
  if [[ $complete == false ]]; then
    # Nothing was promoted from an incomplete draft without a digest, so it can be replaced.
    [[ $(jq .draft <<<"$release") == true && -z $digest ]] || die "release $tag has missing assets"
    log "Replacing the incomplete draft"
    echo build=true
  else
    [[ $(jq .draft <<<"$release") == true || -n $digest ]] || die "published release $tag has no recorded image digest"
    log "Reusing the existing release assets"
    echo build=false
  fi
  echo "digest=$digest"
}

assets() {
  local dir=$work/assets expected=${3-} manifest
  check_commit "$1" "$2"
  gh release download "$1" -R "$GITHUB_REPOSITORY" -p checksums.txt -p '*.tar.gz' -D "$dir"
  manifest=$(sha256sum <"$dir/checksums.txt")
  manifest=${manifest%% *}
  if (($# > 2)); then
    [[ $manifest == "$expected" ]] || die "checksums.txt is not the one verified earlier"
  fi
  "$(dirname "$0")/check-archives.sh" "$dir" "${1#v}" "$2"
  echo "manifest=$manifest"
}

image() {
  local version=${1#v} commit=$2 digest=$3 platforms arch labels actual
  [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]] || die "invalid image digest"
  # Buildx stores attestations as extra entries with an unknown platform.
  platforms=$(crane manifest "$IMAGE@$digest" |
    jq -r '[.manifests[].platform | select(.os != "unknown") | "\(.os)/\(.architecture)"] | sort | join(" ")')
  [[ $platforms == "linux/amd64 linux/arm64" ]] || die "image has unexpected platforms: $platforms"
  for arch in amd64 arm64; do
    labels=$(crane config --platform "linux/$arch" "$IMAGE@$digest" | jq -c '.config.Labels // {}')
    actual=$(jq -r '.["org.opencontainers.image.revision"]' <<<"$labels")
    [[ $actual == "$commit" ]] || die "linux/$arch image was built from $actual, expected $commit"
    actual=$(jq -r '.["org.opencontainers.image.version"]' <<<"$labels")
    [[ $actual == "$version" ]] || die "linux/$arch image has version $actual, expected $version"
  done
}

# Prints the digest behind a container tag, or nothing if the tag does not exist.
# Listing first separates a missing tag from a registry error.
tag_digest() {
  local tags
  tags=$(crane ls "$IMAGE")
  if grep -Fxq -- "$1" <<<"$tags"; then crane digest "$IMAGE:$1"; fi
}

move_tag() {
  local actual
  crane tag "$IMAGE@$2" "$1"
  actual=$(crane digest "$IMAGE:$1")
  [[ $actual == "$2" ]] || die "$IMAGE:$1 resolves to $actual, expected $2"
  log "$IMAGE:$1 -> $2"
}

# True if no published stable release is newer than this tag.
is_newest() {
  local all published newest
  is_stable "$1" || return 1
  all=$(releases) || die "cannot list releases"
  published=$(jq -r '.[] | select((.draft or .prerelease) | not) | .tag_name' <<<"$all") || die "cannot read releases"
  newest=$( { echo "$1"; grep -E "$stable_pattern" <<<"$published" || true; } | sort -V | tail -n 1)
  [[ $newest == "$1" ]]
}

promote() {
  local tag=$1 commit=$2 digest=$3 manifest=$4 release recorded draft alias current newest=false prerelease=true default
  # The draft job ran both binaries. The same checksums mean the same archives,
  # so there is no need to run the foreign one again.
  assets "$tag" "$commit" "$manifest" >/dev/null
  image "$tag" "$commit" "$digest"
  release=$(find_release "$tag")
  [[ -n $release ]] || die "no release for $tag"
  draft=$(jq .draft <<<"$release")
  if is_stable "$tag"; then prerelease=false; fi

  recorded=$(recorded_digest "$tag" "$commit" "$release")
  if [[ -z $recorded ]]; then
    [[ $draft == true ]] || die "published release $tag has no recorded image digest"
  elif [[ $recorded != "$digest" ]]; then
    die "release $tag records $recorded, not $digest"
  fi

  # Look for conflicts before writing anything.
  local missing=()
  for alias in "${tag#v}" "$tag"; do
    current=$(tag_digest "$alias")
    if [[ -z $current ]]; then
      missing+=("$alias")
    elif [[ $current != "$digest" ]]; then
      die "$IMAGE:$alias already points to $current"
    fi
  done

  # Record the digest first so that a retry never needs another build.
  # Only a draft can get here without one.
  if [[ -z $recorded ]]; then
    remove_incomplete "$release" image.json
    jq -n --arg tag "$tag" --arg commit "$commit" --arg image "$IMAGE" --arg digest "$digest" '$ARGS.named' >"$work/image.json"
    gh release upload "$tag" -R "$GITHUB_REPOSITORY" "$work/image.json"
  fi
  for alias in "${missing[@]}"; do move_tag "$alias" "$digest"; done

  if is_newest "$tag"; then newest=true; fi
  if [[ $draft == true ]]; then
    if [[ $newest == true ]]; then
      current=$(tag_digest latest)
      if [[ -n $current ]]; then
        jq -n --arg image "$IMAGE" --arg digest "$current" '$ARGS.named' >"$work/previous-latest.json"
        gh release upload "$tag" -R "$GITHUB_REPOSITORY" "$work/previous-latest.json" --clobber
      fi
    fi
    gh release edit "$tag" -R "$GITHUB_REPOSITORY" --draft=false --prerelease="$prerelease" --latest="$newest"
    log "Published $tag"
  fi

  # Another release may have been published by hand since the first check.
  if ! is_newest "$tag"; then
    log "Leaving latest unchanged"
    return
  fi
  current=$(tag_digest latest)
  if [[ $current != "$digest" ]]; then
    log "Previous latest: ${current:-none}"
    move_tag latest "$digest"
  fi
  default=$(gh api "repos/$GITHUB_REPOSITORY/releases/latest" --jq .tag_name)
  if [[ $default != "$tag" ]]; then
    gh release edit "$tag" -R "$GITHUB_REPOSITORY" --latest
  fi
}

command=${1:-}
case $command:$# in
  validate:2)
    validate "$2"
    echo "version=${2#v}"
    if is_stable "$2"; then echo prerelease=false; else echo prerelease=true; fi
    ;;
  state:3 | assets:3 | assets:4 | image:4 | promote:5)
    validate "$2"
    "$@"
    ;;
  *) die "usage: release.sh validate|state|assets|image|promote ..." ;;
esac
