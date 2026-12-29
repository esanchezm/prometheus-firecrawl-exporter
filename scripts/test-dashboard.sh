#!/usr/bin/env bash
# Prove that check-dashboard.sh rejects broken dashboards.
# shellcheck disable=SC2016 # The single-quoted variables belong to jq.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp "$root/examples/alerts.test.yml" "$tmp/"

# rejected MESSAGE FILTER [JQ OPTION...]: the changed dashboard must fail with this message.
rejected() {
  local message=$1 filter=$2
  shift 2
  jq "$@" "$filter" "$root/examples/grafana.json" >"$tmp/grafana.json"
  if "$root/scripts/check-dashboard.sh" "$tmp" >"$tmp/out" 2>&1; then
    echo "FAIL: accepted a dashboard after: $filter $*" >&2
    exit 1
  fi
  grep -Fq -- "$message" "$tmp/out" || { echo "FAIL: expected: $message" >&2; cat "$tmp/out" >&2; exit 1; }
}

"$root/scripts/check-dashboard.sh" >/dev/null
for name in job instance; do
  rejected "missing job or instance variable" '(.templating.list[] | select(.name == $name) | .name) += "_removed"' --arg name "$name"
  rejected "missing job or instance variable" '.templating.list |= map(select(.name != $name))' --arg name "$name"
done
rejected "missing data source input" '.__inputs = []'
rejected "panel IDs must be unique numbers" '.panels[1].id = .panels[0].id'
rejected "needs a query" '(.panels[] | select(.title == "Pending checks") | .targets) = []'
rejected "does not test the current" '(.panels[] | select(.title == "Pending checks") | .targets[0].expr) += " + 1"'
echo "dashboard scenarios passed"
