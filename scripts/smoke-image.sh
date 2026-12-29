#!/usr/bin/env bash
# Inspect an exporter image and run it against a stub on an isolated network.
# Usage: smoke-image.sh IMAGE [PLATFORM]                 Test a local image, never pull
#        smoke-image.sh --pull IMAGE@DIGEST [PLATFORM]   Pull and test a registry image
# VERSION and REVISION, if set, must match what the exporter reports.
set -euo pipefail

helper=docker.io/library/python:3.14.11-alpine@sha256:9d944bbbe74e157fd2489f44c5217fdf29c5edde90a11f1a99626570ae0ce193
pull=false
if [[ ${1:-} == --pull ]]; then
  pull=true
  shift
fi
image=${1:?missing image}
platform=${2:-linux/amd64}
engine=${CONTAINER_ENGINE:-docker}
name=exporter-smoke-$$
work=$(mktemp -d)
container=
cleanup() {
  "$engine" rm -f "$name-default" "$name-override" "$name-files" "$name-stub" >/dev/null 2>&1 || true
  "$engine" network rm "$name" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
fail() {
  echo "error: $platform: $*" >&2
  if [[ -n $container ]]; then "$engine" logs "$container" >&2 || true; fi
  exit 1
}

if [[ $pull == true ]]; then
  [[ $image =~ @sha256:[0-9a-f]{64}$ ]] || fail "--pull needs an image digest"
  "$engine" pull --platform "$platform" "$image" >/dev/null || fail "cannot pull the image"
else
  "$engine" image inspect "$image" >/dev/null || fail "image not found locally"
fi

setting() { "$engine" image inspect -f "$1" "$image"; }
equal() { [[ $2 == "$3" ]] || fail "$1 is $2, expected $3"; }
equal platform "$(setting '{{.Os}}/{{.Architecture}}')" "$platform"
equal user "$(setting '{{.Config.User}}')" 65532:65532
equal entrypoint "$(setting '{{json .Config.Entrypoint}}')" '["/exporter"]'
equal ports "$(setting '{{json .Config.ExposedPorts}}')" '{"9716/tcp":{}}'

create() { "$engine" create --pull never --platform "$platform" "$@"; }
create --name "$name-files" "$image" >/dev/null
"$engine" cp "$name-files:/etc/ssl/certs/ca-certificates.crt" "$work/ca.crt"
grep -q 'BEGIN CERTIFICATE' "$work/ca.crt" || fail "no CA certificates"

exporter() { "$engine" run --rm --pull never --platform "$platform" --network none "$image" "$@" 2>&1; }
output=$(exporter -version) || fail "-version failed: $output"
grep -Fxq "platform: $platform" <<<"$output" || fail "wrong platform: $output"
if [[ -n ${VERSION:-} ]]; then
  grep -Fxq "prometheus-firecrawl-exporter $VERSION" <<<"$output" || fail "wrong version: $output"
fi
if [[ -n ${REVISION:-} ]]; then
  grep -Fxq "revision: $REVISION" <<<"$output" || fail "wrong revision: $output"
fi
output=$(exporter -help) || fail "-help failed: $output"
grep -Fq '(default ":9716")' <<<"$output" || fail "wrong default listen address"

# The stub container also sends the requests, so nothing is published on the host.
"$engine" network create --internal "$name" >/dev/null
"$engine" run -d --name "$name-stub" --network "$name" "$helper" python3 -c '
import http.server

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        ready = self.path == "/v0/health/readiness"
        self.send_response(200 if ready else 404)
        self.end_headers()
        if ready:
            self.wfile.write(b"{\"status\":\"ok\"}")

http.server.ThreadingHTTPServer(("", 8000), Handler).serve_forever()
' >/dev/null
"$engine" exec -i "$name-stub" python3 - >/dev/null <<'PY' || fail "stub did not start"
import socket, time
for _ in range(100):
    try:
        socket.create_connection(("127.0.0.1", 8000), 1).close()
        break
    except OSError:
        time.sleep(0.1)
else:
    raise SystemExit(1)
PY

check() {
  local port=$1 code
  container=$2
  shift 2
  create --name "$container" --network "$name" --read-only "$image" -api "http://$name-stub:8000" "$@" >/dev/null
  "$engine" start "$container" >/dev/null
  "$engine" exec -i "$name-stub" python3 - "http://$container:$port" <<'PY' || fail "no passing result on port $port"
import sys, time, urllib.request
url, deadline = sys.argv[1], time.monotonic() + 30
want = b'firecrawl_probe_success{probe="readiness"} 1\n'
while True:
    try:
        healthy = urllib.request.urlopen(url + "/-/healthy", timeout=5).status == 200
        if healthy and want in urllib.request.urlopen(url + "/metrics", timeout=5).read():
            break
    except OSError as error:
        if time.monotonic() > deadline:
            raise SystemExit(str(error))
    if time.monotonic() > deadline:
        raise SystemExit("readiness probe never passed")
    time.sleep(0.2)
PY
  "$engine" stop -t 10 "$container" >/dev/null
  code=$("$engine" inspect -f '{{.State.ExitCode}}' "$container")
  equal "exit code after SIGTERM" "$code" 0
}
check 9716 "$name-default"
check 9800 "$name-override" -listen=:9800
echo "$platform passed"
