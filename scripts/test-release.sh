#!/usr/bin/env bash
# Exercise release.sh with a temporary registry and a simulated GitHub.
# Needs crane, go, jq and git. Nothing outside the temporary directory is changed.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
registry_pid=
cleanup() {
  if [[ -n $registry_pid ]]; then kill "$registry_pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT

project=prometheus-firecrawl-exporter
release=$root/scripts/release.sh
export FAKE=$tmp/github CALLS=$tmp/calls REAL_CRANE FAIL="" INTERRUPT=""
REAL_CRANE=$(command -v crane)
mkdir -p "$tmp/bin"

# Stores releases as JSON and assets as files. FAIL makes a matching write fail.
# INTERRUPT names an asset whose upload leaves an empty "starter" entry, as GitHub does.
cat >"$tmp/bin/gh" <<'GH'
#!/usr/bin/env bash
set -euo pipefail
db=$FAKE/releases.json
save() { jq "$@" "$db" >"$db.new" && mv "$db.new" "$db"; }
args="$*"
case $args in
  "api -X DELETE repos/$GITHUB_REPOSITORY/releases/assets/"*)
    id=${args##*/assets/}
    echo "gh delete $id" >>"$CALLS"
    save --arg id "$id" 'map(.assets |= map(select(.id != $id)))'
    exit ;;
  "api --paginate --slurp "*) jq '[.]' "$db"; exit ;;
  "api "*/commits/refs/tags/*) cat "$FAKE/commit"; exit ;;
  "api "*/releases/latest*) cat "$FAKE/latest"; exit ;;
esac
[[ $1 == release ]] || { echo "unexpected gh $args" >&2; exit 1; }
action=$2 tag=$3
shift 3
if [[ $action == download ]]; then
  patterns=() dir=.
  while (($#)); do
    case $1 in
      -p) patterns+=("$2"); shift 2 ;;
      -D) dir=$2; shift 2 ;;
      -R) shift 2 ;;
      --clobber) shift ;;
      *) exit 1 ;;
    esac
  done
  mkdir -p "$dir"
  for pattern in "${patterns[@]}"; do
    # shellcheck disable=SC2086
    cp "$FAKE/assets/$tag/"$pattern "$dir/"
  done
  exit
fi
echo "gh $action $tag $*" >>"$CALLS"
if [[ -n $FAIL && "gh $action $tag" == "$FAIL" ]]; then echo "simulated failure" >&2; exit 1; fi
case $action in
  upload)
    for arg; do
      [[ -f $arg ]] || continue
      name=${arg##*/}
      if [[ " $* " != *" --clobber "* ]] && jq -e --arg tag "$tag" --arg name "$name" 'any(.[] | select(.tag_name == $tag) | .assets[]; .name == $name)' "$db" >/dev/null; then
        echo "asset $name already exists" >&2
        exit 1
      fi
      status=uploaded
      if [[ $name == "$INTERRUPT" ]]; then status=starter; fi
      if [[ $status == uploaded ]]; then cp "$arg" "$FAKE/assets/$tag/$name"; fi
      save --arg tag "$tag" --arg name "$name" --arg status "$status" 'map(if .tag_name == $tag then .assets |= (map(select(.name != $name)) + [{id: "\($tag)-\($name)", name: $name, state: $status}]) else . end)'
      if [[ $status == starter ]]; then echo "simulated interruption" >&2; exit 1; fi
    done ;;
  edit)
    for arg; do
      case $arg in
        --draft=* | --prerelease=*)
          key=${arg%%=*}
          save --arg tag "$tag" --arg key "${key#--}" --argjson value "${arg#*=}" 'map(if .tag_name == $tag then .[$key] = $value else . end)' ;;
        --latest | --latest=true) echo "$tag" >"$FAKE/latest" ;;
      esac
    done ;;
  *) exit 1 ;;
esac
GH
cat >"$tmp/bin/crane" <<'CRANE'
#!/usr/bin/env bash
if [[ $1 == tag ]]; then
  echo "crane tag $3" >>"$CALLS"
  if [[ -n $FAIL && "crane tag $3" == "$FAIL" ]]; then echo "simulated failure" >&2; exit 1; fi
fi
if [[ $1 == "$FAIL" ]]; then echo "simulated failure" >&2; exit 1; fi
exec "$REAL_CRANE" "$@"
CRANE
chmod +x "$tmp/bin/"*

# A disposable repository gives the fixture binaries a clean revision.
src=$tmp/src
mkdir "$src"
(cd "$root" && git ls-files -co --exclude-standard | while read -r f; do [[ ! -f $f ]] || printf '%s\0' "$f"; done | tar --null -T - -cf -) | tar -xf - -C "$src"
cd "$src"
git init -q
git add -A
git -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false commit -qm fixture
commit=$(git rev-parse HEAD)
mapfile -t files < <(git ls-files LICENSE README.md CHANGELOG.md logo.png 'examples/*' 'grafana/*' 'config.*.example')
for arch in amd64 arm64; do
  mkdir -p "$tmp/build-$arch"
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -o "$tmp/build-$arch/$project" .
done

# Prints a directory with one archive per architecture, built once per version.
fixtures() (
  cd "$src"
  version=$1 dir=$tmp/fixtures/$1
  if [[ ! -d $dir ]]; then
    mkdir -p "$dir"
    for arch in amd64 arm64; do
      CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -buildvcs=true -trimpath \
        -ldflags "-X main.version=$version -X main.revision=$commit" -o "$dir/$project" .
      tar -czf "$dir/$arch.tar.gz" "${files[@]}" -C "$dir" "$project"
    done
  fi
  echo "$dir"
)

"$REAL_CRANE" registry serve --address 127.0.0.1:0 >"$tmp/registry.log" 2>&1 &
registry_pid=$!
for _ in {1..100}; do
  port=$(grep -oE 'port [0-9]+|:[0-9]+$' "$tmp/registry.log" | grep -oE '[0-9]+' | tail -n 1 || true)
  [[ -z $port ]] || break
  sleep 0.1
done
[[ -n $port ]] || { cat "$tmp/registry.log"; exit 1; }
export PATH=$tmp/bin:$PATH GITHUB_REPOSITORY=example/exporter IMAGE

fail() { echo "FAIL: $scenario: $*" >&2; cat "$tmp/out" "$CALLS" >&2; exit 1; }
begin() {
  scenario=$1
  IMAGE=127.0.0.1:$port/test$((++count))
  rm -rf "$FAKE"
  mkdir -p "$FAKE/assets"
  echo '[]' >"$FAKE/releases.json"
  echo "$commit" >"$FAKE/commit"
  : >"$FAKE/latest"
  : >"$CALLS"
  FAIL=
  INTERRUPT=
}
count=0
declare -A manifests
# Adds the checksums of the original draft to a promote call that has none.
run() {
  if [[ $1 == promote && $# == 4 ]]; then set -- "$@" "${manifests[tag:$2]:-none}"; fi
  "$release" "$@" >"$tmp/out" 2>&1
}
ok() { run "$@" || fail "$* failed"; }
rejected() { if run "$@"; then fail "$* succeeded"; fi; }
calls() { [[ $(cat "$CALLS") == "$1" ]] || fail "expected calls: $1"; }
reason() { grep -Fq -- "$1" "$tmp/out" || fail "expected error: $1"; }
output() { grep -Fxq -- "$1" "$tmp/out" || fail "missing output $1"; }
field() { [[ $(jq -r --arg tag "$1" ".[] | select(.tag_name == \$tag) | .$2" "$FAKE/releases.json") == "$3" ]] || fail "$1 $2 is not $3"; }
points() { [[ $("$REAL_CRANE" digest "$IMAGE:$1") == "$2" ]] || fail "$1 does not point to $2"; }
absent() { if "$REAL_CRANE" digest "$IMAGE:$1" >/dev/null 2>&1; then fail "$1 exists"; fi; }

# Creates what GoReleaser would upload.
draft() {
  local tag=$1 dir=$FAKE/assets/$1 arch built
  built=$(fixtures "${tag#v}")
  mkdir -p "$dir"
  for arch in amd64 arm64; do cp "$built/$arch.tar.gz" "$dir/${project}_${tag#v}_linux_$arch.tar.gz"; done
  (cd "$dir" && sha256sum -- *.tar.gz >checksums.txt)
  manifests[tag:$tag]=$(sha256sum <"$dir/checksums.txt" | cut -d ' ' -f 1)
  jq --arg tag "$tag" --argjson assets "$(cd "$dir" && printf '%s\n' * | jq -R --arg tag "$tag" '{id: "\($tag)-\(.)", name: ., state: "uploaded"}' | jq -s .)" \
    '. + [{tag_name: $tag, draft: true, prerelease: false, assets: $assets}]' "$FAKE/releases.json" >"$tmp/new.json"
  mv "$tmp/new.json" "$FAKE/releases.json"
}

# Pushes a staged index and stores its digest in $digest.
stage() {
  local version=$1 revision=${2:-$commit} build=${3:-1} arch refs=()
  for arch in amd64 arm64; do
    tar -cf "$tmp/layer.tar" -C "$tmp/build-$arch" "$project"
    "$REAL_CRANE" append --oci-empty-base -f "$tmp/layer.tar" -t "$IMAGE:part-$arch" >/dev/null 2>&1
    "$REAL_CRANE" mutate "$IMAGE:part-$arch" --set-platform "linux/$arch" -t "$IMAGE:part-$arch" \
      -l "org.opencontainers.image.revision=$revision" -l "org.opencontainers.image.version=$version" -l "build=$build" >/dev/null 2>&1
    refs+=(-m "$IMAGE:part-$arch")
  done
  "$REAL_CRANE" index append "${refs[@]}" -t "$IMAGE:staging-$commit" >/dev/null 2>&1
  digest=$("$REAL_CRANE" digest "$IMAGE:staging-$commit")
}

begin "tag validation"
long=v1.2.3-$(printf 'a%.0s' {1..121})
for tag in v0.1.0 v1.2.3 v10.20.30 v1.2.0-rc.1 v1.2.0-0 v1.2.0-alpha-1.0a "$long"; do ok validate "$tag"; done
for tag in vnext v1 v1.2 v1.2.3.4 1.2.3 v01.2.3 v1.02.3 v1.2.03 v1.2.3- v1.2.3-rc..1 v1.2.3-01 v1.2.3+build v1.2.3-rc.1+build 'v1.2.3 ' $'v1.2.3\nx' v1.2.3-rc_1 V1.2.3 '' "${long}a"; do
  rejected validate "$tag"
  rejected promote "$tag" "$commit" sha256:0
done
ok validate v1.2.0-rc.1
output version=1.2.0-rc.1
output prerelease=true
calls ""

begin "first stable release"
ok state v1.0.0 "$commit"
output build=true
draft v1.0.0
stage 1.0.0
ok promote v1.0.0 "$commit" "$digest"
field v1.0.0 draft false
for alias in 1.0.0 v1.0.0 latest; do points "$alias" "$digest"; done
[[ ! -e $FAKE/assets/v1.0.0/previous-latest.json ]] || fail "recorded a previous latest"
: >"$CALLS"
ok promote v1.0.0 "$commit" "$digest"
calls ""
first=$digest

scenario="prerelease"
draft v1.2.0-rc.1
stage 1.2.0-rc.1
ok promote v1.2.0-rc.1 "$commit" "$digest"
field v1.2.0-rc.1 draft false
field v1.2.0-rc.1 prerelease true
points 1.2.0-rc.1 "$digest"
points v1.2.0-rc.1 "$digest"
points latest "$first"
[[ $(<"$FAKE/latest") == v1.0.0 ]] || fail "GitHub default changed"

scenario="registry failure between aliases"
draft v1.10.0
stage 1.10.0
export FAIL="crane tag v1.10.0"
rejected promote v1.10.0 "$commit" "$digest"
field v1.10.0 draft true
points 1.10.0 "$digest"
absent v1.10.0
points latest "$first"
FAIL=
ok state v1.10.0 "$commit"
output build=false
output "digest=$digest"
: >"$CALLS"
ok promote v1.10.0 "$commit" "$digest"
calls "crane tag v1.10.0
gh upload v1.10.0 -R $GITHUB_REPOSITORY $(sed -n 's/.* \(.*previous-latest.json\) .*/\1/p' "$CALLS") --clobber
gh edit v1.10.0 -R $GITHUB_REPOSITORY --draft=false --prerelease=false --latest=true
crane tag latest"
points latest "$digest"
[[ $(jq -r .digest "$FAKE/assets/v1.10.0/previous-latest.json") == "$first" ]] || fail "wrong rollback digest"
newer=$digest

scenario="older stable release finishes last"
draft v1.9.0
stage 1.9.0
ok promote v1.9.0 "$commit" "$digest"
field v1.9.0 draft false
points 1.9.0 "$digest"
points latest "$newer"
[[ $(<"$FAKE/latest") == v1.10.0 ]] || fail "GitHub default changed"

scenario="failure before latest"
draft v2.0.0
stage 2.0.0
FAIL="crane tag latest"
rejected promote v2.0.0 "$commit" "$digest"
field v2.0.0 draft false
points latest "$newer"
FAIL=
ok state v2.0.0 "$commit"
output build=false
output "digest=$digest"
: >"$CALLS"
ok promote v2.0.0 "$commit" "$digest"
calls "crane tag latest"
points latest "$digest"

begin "failure before any registry write"
draft v1.0.0
ok state v1.0.0 "$commit"
output build=false
output digest=
ok assets v1.0.0 "$commit"
calls ""
field v1.0.0 draft true

scenario="publishing fails"
stage 1.0.0
FAIL="gh edit v1.0.0"
rejected promote v1.0.0 "$commit" "$digest"
field v1.0.0 draft true
absent latest
FAIL=
ok promote v1.0.0 "$commit" "$digest"
points latest "$digest"

begin "conflicts stop before writing"
draft v1.0.0
stage 1.0.0
good=$digest
stage other
"$REAL_CRANE" tag "$IMAGE@$digest" v1.0.0 >/dev/null 2>&1
rejected promote v1.0.0 "$commit" "$good"
reason "already points to"
calls ""
absent 1.0.0
rejected promote v1.0.0 "${commit/?/x}" "$good"
stage 1.0.0 "${commit/?/x}"
rejected promote v1.0.0 "$commit" "$digest"
echo moved >"$FAKE/commit"
rejected state v1.0.0 "$commit"
rejected promote v1.0.0 "$commit" "$good"
calls ""

begin "unreadable registry"
draft v1.0.0
stage 1.0.0
FAIL="ls"
rejected promote v1.0.0 "$commit" "$digest"
calls ""

begin "recorded digest differs"
draft v1.0.0
stage 1.0.0
FAIL="crane tag 1.0.0"
rejected promote v1.0.0 "$commit" "$digest"
FAIL=
recorded=$digest
stage 1.0.0 "$commit" 2
: >"$CALLS"
rejected promote v1.0.0 "$commit" "$digest"
reason "records $recorded"
calls ""
file=$FAKE/assets/v1.0.0/image.json
jq '.image = "ghcr.io/other/exporter"' "$file" >"$tmp/new.json"
cp "$tmp/new.json" "$file"
rejected state v1.0.0 "$commit"
reason "image repository"
rejected promote v1.0.0 "$commit" "$recorded"
reason "image repository"
calls ""

begin "image from another version"
draft v1.2.0
stage 1.2.0-rc.1
rejected image v1.2.0 "$commit" "$digest"
reason "has version 1.2.0-rc.1"
rejected promote v1.2.0 "$commit" "$digest"
calls ""
absent 1.2.0

begin "interrupted digest upload"
draft v1.0.0
stage 1.0.0
INTERRUPT=image.json
rejected promote v1.0.0 "$commit" "$digest"
absent 1.0.0
INTERRUPT=
ok state v1.0.0 "$commit"
output build=false
output digest=
# Conflicts still win over the cleanup.
"$REAL_CRANE" tag "$IMAGE:part-amd64" v1.0.0 >/dev/null 2>&1
: >"$CALLS"
rejected promote v1.0.0 "$commit" "$digest"
reason "already points to"
calls ""
"$REAL_CRANE" tag "$IMAGE@$digest" v1.0.0 >/dev/null 2>&1
ok promote v1.0.0 "$commit" "$digest"
[[ $(head -n 1 "$CALLS") == "gh delete v1.0.0-image.json" ]] || fail "incomplete asset not deleted"
[[ $(grep -c "gh delete" "$CALLS") == 1 ]] || fail "deleted other assets"
field v1.0.0 draft false
points latest "$digest"
first=$digest

scenario="interrupted rollback upload"
draft v1.1.0
stage 1.1.0
INTERRUPT=previous-latest.json
rejected promote v1.1.0 "$commit" "$digest"
field v1.1.0 draft true
points latest "$first"
INTERRUPT=
ok promote v1.1.0 "$commit" "$digest"
points latest "$digest"
[[ $(jq -r .digest "$FAKE/assets/v1.1.0/previous-latest.json") == "$first" ]] || fail "wrong rollback digest"

scenario="published release with an incomplete digest"
jq 'map(.assets |= map(if .name == "image.json" then .state = "starter" else . end))' "$FAKE/releases.json" >"$tmp/new.json"
cp "$tmp/new.json" "$FAKE/releases.json"
: >"$CALLS"
rejected promote v1.1.0 "$commit" "$digest"
reason "no recorded image digest"
calls ""

begin "corrupt archive"
draft v1.0.0
stage 1.0.0
echo x >>"$FAKE/assets/v1.0.0/${project}_1.0.0_linux_arm64.tar.gz"
rejected assets v1.0.0 "$commit"
rejected promote v1.0.0 "$commit" "$digest"
calls ""

begin "swapped architectures"
draft v1.0.0
(cd "$FAKE/assets/v1.0.0" && cp "$tmp/fixtures/1.0.0/amd64.tar.gz" "${project}_1.0.0_linux_arm64.tar.gz" && sha256sum -- *.tar.gz >checksums.txt)
rejected assets v1.0.0 "$commit"

begin "binaries from another version"
draft v1.0.0
(cd "$FAKE/assets/v1.0.0" && cp "$(fixtures 1.0.1)/amd64.tar.gz" "${project}_1.0.0_linux_amd64.tar.gz" &&
  cp "$(fixtures 1.0.1)/arm64.tar.gz" "${project}_1.0.0_linux_arm64.tar.gz" && sha256sum -- *.tar.gz >checksums.txt)
rejected assets v1.0.0 "$commit"
reason "unexpected version output"

begin "arm64 archive replaced after verification"
draft v1.0.0
stage 1.0.0
ok assets v1.0.0 "$commit"
output "manifest=${manifests[tag:v1.0.0]}"
(cd "$FAKE/assets/v1.0.0" && cp "$(fixtures 1.0.1)/arm64.tar.gz" "${project}_1.0.0_linux_arm64.tar.gz" && sha256sum -- *.tar.gz >checksums.txt)
rejected promote v1.0.0 "$commit" "$digest"
reason "not the one verified earlier"
rejected promote v1.0.0 "$commit" "$digest" ""
reason "not the one verified earlier"
calls ""
absent 1.0.0
absent latest
field v1.0.0 draft true

begin "archive contents"
for change in missing extra; do
  dir=$tmp/$change
  cp -R "$(fixtures 1.0.0)" "$dir"
  tree=$dir/tree
  mkdir "$tree"
  tar -xzf "$dir/arm64.tar.gz" -C "$tree"
  if [[ $change == missing ]]; then rm "$tree/examples/render.html"; else touch "$tree/config.yml"; fi
  (cd "$tree" && find . -type f -printf '%P\n' | tar -czf "../${project}_1.0.0_linux_arm64.tar.gz" -T -)
  mv "$dir/amd64.tar.gz" "$dir/${project}_1.0.0_linux_amd64.tar.gz"
  (cd "$dir" && rm arm64.tar.gz && sha256sum -- *.tar.gz >checksums.txt)
  if "$root/scripts/check-archives.sh" "$dir" 1.0.0 "$commit" >"$tmp/out" 2>&1; then fail "accepted $change file"; fi
  reason "unexpected contents"
done

begin "incomplete draft"
draft v1.0.0
jq 'map(.assets |= map(select(.name != "checksums.txt")))' "$FAKE/releases.json" >"$tmp/new.json"
cp "$tmp/new.json" "$FAKE/releases.json"
ok state v1.0.0 "$commit"
output build=true
jq 'map(.draft = false)' "$tmp/new.json" >"$FAKE/releases.json"
rejected state v1.0.0 "$commit"

echo "release scenarios passed"
