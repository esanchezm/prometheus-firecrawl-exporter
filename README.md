# Prometheus Firecrawl Exporter

Can Firecrawl still extract the text you expect? A healthy API can return an empty document, a blocked page or a JavaScript shell. This exporter checks the result, not just the HTTP status.

## Quick start

With Go 1.26 or newer and a self-hosted Firecrawl instance:

```sh
go build -o prometheus-firecrawl-exporter .
./prometheus-firecrawl-exporter -api http://127.0.0.1:3002
```

In another terminal, run `curl -fsS http://127.0.0.1:9716/metrics`. By default only readiness runs. `/-/healthy` checks the exporter itself.

### Functional checks

Use a small public page you control. Replace the example URLs before starting:

```sh
./prometheus-firecrawl-exporter \
  -api http://127.0.0.1:3002 \
  -scrape-url https://example.org/canary -expect 'Static check passed' \
  -js-url https://example.org/render -js-expect 'Browser check passed' \
  -search 'Prometheus monitoring' \
  -interval 5m -timeout 30s
```

Each probe starts immediately and waits one interval after completion. Probes run independently, never overlap with themselves and do not retry. Prometheus reads the latest completed results from memory; scraping more often does not create extra requests. A probe has no series until its first result. Each enabled API operation may incur charges or upstream traffic. At five-minute intervals, three functional checks can make up to 864 calls per day per replica, excluding readiness.

| `probe` | Endpoint | Pass condition after HTTP 2xx |
| --- | --- | --- |
| `readiness` | GET `/v0/health/readiness` | `status` is `ok` |
| `scrape` | POST `/v2/scrape` | Successful response, nonempty Markdown, optional case-sensitive substring, no target HTTP error |
| `javascript` | POST `/v2/scrape` | Same as scrape, with a 1 s wait and a mandatory rendered marker |
| `search` | POST `/v2/search` | Successful response with a nonempty URL in the first web result |
| `playwright` | GET `/health` on `-playwright` | Healthy status, nonnegative active count and positive page limit |

Both extraction probes send `maxAge: 0`. For the JavaScript check, serve [this fixture](examples/render.html) from a URL reachable by Firecrawl. The marker must appear only after JavaScript executes. Success does not identify which browser engine ran. Search intentionally treats zero hits as failure: choose a stable query. Responses over 4 MiB, redirects from the API, timeouts and malformed JSON fail the probe.

### Container

```sh
docker build -t firecrawl-exporter .
docker run --rm --network firecrawl_backend -p 127.0.0.1:9716:9716 \
  firecrawl-exporter -api http://api:3002 -playwright http://playwright-service:3000
```

Adjust the network and service names to match your deployment. The image runs as UID 65532 and listens on `:9716`; the standalone binary defaults to loopback. Keep the listener private. Set `FIRECRAWL_API_KEY` if required. The exporter sends it only to the configured API, never to the separate Playwright service. Use HTTPS across untrusted networks. Do not put secrets in command-line arguments.

## Prometheus and Grafana

```yaml
scrape_configs:
  - job_name: firecrawl
    scrape_interval: 30s
    static_configs:
      - targets: ['127.0.0.1:9716']
```

Use the exporter address as seen from Prometheus. Import [the dashboard](examples/grafana.json) and select the Prometheus data source. Load [the alert rules](examples/alerts.yml) via `rule_files`. Adjust the job name, failure window and stale threshold if you change the schedule. Add `absent(firecrawl_probe_success{job="firecrawl",probe="scrape"})` if extraction must always be configured.

| Metric | Meaning |
| --- | --- |
| `firecrawl_probe_success` | Last result, 1 for pass or 0 for fail |
| `firecrawl_probe_http_status_code` | Endpoint status, not target page status; 0 without a response |
| `firecrawl_probe_duration_seconds` | Wall time of the last attempt |
| `firecrawl_probe_timestamp_seconds` | Unix completion time, including failed attempts |
| `firecrawl_probe_runs_total` | Completed attempts since startup |
| `firecrawl_probe_failures_total` | Failed attempts since startup |
| `firecrawl_playwright_active_pages` | Current page count when available |
| `firecrawl_playwright_max_pages` | Concurrent page limit when available |

Only `firecrawl_probe_*` metrics carry the bounded `probe` label. No URLs, queries, response text or tokens appear in labels. For a failure ratio, divide `increase(firecrawl_probe_failures_total[1h])` by `increase(firecrawl_probe_runs_total[1h])` rather than counting repeated Prometheus samples.

## Development

```sh
go test -race -cover ./...
go vet ./...
promtool check rules examples/alerts.yml
```

The Go tests use local HTTP servers. They need no live Firecrawl instance or API key.
