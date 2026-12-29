# Changelog

## 1.0.0

### Upgrade notes

Some configurations that used to start are now rejected:

- `api` and `playwright` can no longer contain a query string or fragment, not even a bare `?` or `#`. Both sent probes to the wrong address. Reverse-proxy paths still work.
- URLs with an empty port, port 0 or a port above 65535 are refused.
- `search`, `expect` and `js-expect` cannot consist only of whitespace.

A scrape or JavaScript probe now fails if Firecrawl reports a target page status below 200, including an explicit 0. Responses with a missing or null status still pass if the other conditions hold.

The exporter has a new metric and the example files use it. Import the dashboard again and reload the alert rules after upgrading the exporter. With an older exporter, the enabled and pending panels show no data and the new alert stays silent.

Failure log lines now end with `reason=` and `duration=`. The existing fields are unchanged.

### Added

- `firecrawl_probe_enabled` reports each configured probe, even before its first result.
- A `FirecrawlProbeMissing` alert for enabled probes that never report, and rule tests in `examples/alerts.test.yml`.
- Enabled and pending counts in the Grafana dashboard.
- Failure reasons in the log, with a troubleshooting table in the README.
- `-version` prints the version, commit and platform. Release binaries and images report the same values.

### Fixed

- The exporter binds its listen address before sending any probe. A port conflict no longer causes upstream requests.
- Shutting down cancels running probes and waits for them. Interrupted attempts are not counted as failures.
- A redirect with a malformed `Location` header is reported with its HTTP status instead of 0.
- The example settings expect the text that `examples/render.html` displays. They used to look for `rendered-marker`, which that page never shows.
- Configuration errors name the setting and the rule it broke, without printing its value.
