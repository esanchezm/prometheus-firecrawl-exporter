#!/usr/bin/env bash
# Check the structure of the Grafana dashboard and that its count queries are tested.
# Usage: check-dashboard.sh [DIR], by default the examples directory.
set -euo pipefail
cd "${1:-$(dirname "$0")/../examples}"

jq -e '
  def check(ok; message): if ok then . else error(message) end;
  check(any(.__inputs[]; .name == "DS_PROMETHEUS" and .pluginId == "prometheus"); "missing data source input")
  | check([.templating.list[].name] | ["job", "instance"] - . == []; "missing job or instance variable")
  | check([.panels[].id] | length == (unique | length) and all(type == "number"); "panel IDs must be unique numbers")
  | reduce (.panels[] | select(.type != "row")) as $panel (.;
      check(($panel.targets // []) | length > 0 and all((.expr // "") != "" and .datasource.uid == "${DS_PROMETHEUS}");
        "panel \($panel.id) needs a query and the data source input"))
' grafana.json >/dev/null

# promtool cannot read the dashboard, so alerts.test.yml holds copies of these queries.
for title in "Enabled checks" "Passing checks" "Failing checks" "Pending checks"; do
  query=$(jq -er --arg title "$title" '.panels[] | select(.title == $title) | .targets[0].expr' grafana.json)
  query=${query//\$job/firecrawl}
  query=${query//\$instance/a}
  grep -Fq -- "expr: '$query'" alerts.test.yml || {
    echo "error: alerts.test.yml does not test the current \"$title\" query: $query" >&2
    exit 1
  }
done
echo "dashboard passed"
