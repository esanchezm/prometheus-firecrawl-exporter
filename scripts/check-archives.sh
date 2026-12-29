#!/usr/bin/env bash
# Verify release archives built by GoReleaser.
# Usage: check-archives.sh DIR VERSION COMMIT, from a checkout of that commit.
# Binaries run for the architectures in RUN_ARCHES, by default only this machine's.
# Running a foreign one needs QEMU.
set -euo pipefail
shopt -s inherit_errexit
export LC_ALL=C

dir=$1 version=$2 commit=$3
project=prometheus-firecrawl-exporter
run_arches=${RUN_ARCHES:-$(go env GOHOSTARCH)}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
die() { echo "error: $*" >&2; exit 1; }
archive_name() { echo "${project}_${version}_linux_$1.tar.gz"; }

diff <(awk '{print $2}' "$dir/checksums.txt" | sort) <(archive_name amd64; archive_name arm64) >&2 ||
  die "checksums.txt lists unexpected files"
(cd "$dir" && sha256sum --check --strict checksums.txt >&2) || die "checksum mismatch"

# Tracked files only, so that a local configuration can never be shipped.
{ git ls-files LICENSE README.md CHANGELOG.md logo.png 'examples/*' 'grafana/*' 'config.*.example'; echo "$project"; } | sort >"$work/expected"

for arch in amd64 arm64; do
  name=$(archive_name "$arch")
  diff "$work/expected" <(tar -tzf "$dir/$name" | sort) >&2 || die "unexpected contents in $name"
  out=$work/$arch
  mkdir "$out"
  tar -xzf "$dir/$name" -C "$out"
  for file in LICENSE README.md CHANGELOG.md logo.png config.env.example config.yml.example \
    examples/{alerts.yml,grafana.json,render.html} grafana/{README.md,screenshot.png} "$project"; do
    [[ -s $out/$file ]] || die "$name has no $file"
  done
  [[ -x $out/$project ]] || die "binary in $name is not executable"

  info=$(go version -m "$out/$project")
  for setting in "GOOS=linux" "GOARCH=$arch" "vcs.revision=$commit" "vcs.modified=false"; do
    grep -Fq "$setting" <<<"$info" || die "binary in $name was not built with $setting"
  done

  while IFS=: read -r file link; do
    target=${link%%#*}
    [[ -z $target || -e $(dirname "$out/$file")/$target ]] || die "$file in $name links to missing $target"
  done < <(cd "$out"; grep -oHE '\]\([^)]+\)|(src|href)="[^"]+"' -- *.md grafana/*.md |
    sed -E 's/:\]\((.*)\)$/:\1/; s/:(src|href)="(.*)"$/:\2/' | grep -vE '^[^:]+:(https?|mailto):' || true)
done

for arch in $run_arches; do
  binary=$work/$arch/$project
  expected=$(printf '%s %s\nrevision: %s\nplatform: linux/%s' "$project" "$version" "$commit" "$arch")
  actual=$("$binary" -config=/does/not/exist -version) || die "cannot run the $arch binary"
  [[ $actual == "$expected" ]] || die "unexpected version output from $arch: $actual"
  help=$("$binary" -help 2>&1) || die "-help failed on $arch"
  grep -Fq '(default "127.0.0.1:9716")' <<<"$help" || die "$arch binary has another default listen address"
  echo "$arch archive passed and its binary ran" >&2
done
