# Prometheus Firecrawl exporter

<p align="center">
  <img src="./logo.png" height="230" alt="Firecrawl exporter">
</p>

A Prometheus exporter for self-hosted [Firecrawl](https://github.com/firecrawl/firecrawl). Check whether Firecrawl can scrape a page, render JavaScript and return search results, even when the API reports that everything is healthy.

![License](https://img.shields.io/github/license/esanchezm/prometheus-firecrawl-exporter?style=for-the-badge) ![Maintenance](https://img.shields.io/maintenance/yes/2026?style=for-the-badge) ![CI](https://img.shields.io/github/actions/workflow/status/esanchezm/prometheus-firecrawl-exporter/ci.yml?style=for-the-badge) ![Forks](https://img.shields.io/github/forks/esanchezm/prometheus-firecrawl-exporter?style=for-the-badge) ![Stars](https://img.shields.io/github/stars/esanchezm/prometheus-firecrawl-exporter?style=for-the-badge) ![Go](https://img.shields.io/github/go-mod/go-version/esanchezm/prometheus-firecrawl-exporter?style=for-the-badge)

## How to use it

Download a Linux binary from [Releases](https://github.com/esanchezm/prometheus-firecrawl-exporter/releases) or build it with Go 1.26 or newer:

```bash
git clone https://github.com/esanchezm/prometheus-firecrawl-exporter.git
cd prometheus-firecrawl-exporter
go build -o prometheus-firecrawl-exporter .
./prometheus-firecrawl-exporter -api http://127.0.0.1:3002
```

You can also run it in Docker. Use the network and service names from your Firecrawl deployment:

```bash
docker run --rm \
    --network firecrawl_backend \
    -e FIRECRAWL_API=http://api:3002 \
    -e FIRECRAWL_PLAYWRIGHT=http://playwright-service:3000 \
    -p 127.0.0.1:9716:9716 \
    ghcr.io/esanchezm/prometheus-firecrawl-exporter:latest
```

Check the results with `curl -fsS http://127.0.0.1:9716/metrics`. The `/-/healthy` endpoint checks the exporter itself.

Add this job under `scrape_configs` in `prometheus.yml`. Replace the address if Prometheus runs on another host or in another container.

```yaml
  - job_name: firecrawl
    scrape_interval: 30s
    static_configs:
      - targets: ['127.0.0.1:9716']
```

### Configuration

Only the readiness check runs by default. Set environment variables as in [config.env.example](config.env.example), or pass `-config config.yml` using [config.yml.example](config.yml.example) as a starting point. Command-line flags override environment variables, which override YAML. YAML keys match the flag names without the leading dash.

| Environment variable | Flag | Default | Description |
| --- | --- | --- | --- |
| `FIRECRAWL_API` | `-api` | `http://127.0.0.1:3002` | Firecrawl base URL, without `/v2` |
| `FIRECRAWL_API_KEY` | — | Empty | Optional bearer token for Firecrawl, never sent to Playwright |
| `FIRECRAWL_SCRAPE_URL` | `-scrape-url` | Disabled | Page to extract as Markdown |
| `FIRECRAWL_EXPECT` | `-expect` | Empty | Case-sensitive text required in the extracted page |
| `FIRECRAWL_JS_URL` | `-js-url` | Disabled | Page that needs JavaScript to display the expected text |
| `FIRECRAWL_JS_EXPECT` | `-js-expect` | Empty | Required with `-js-url` |
| `FIRECRAWL_SEARCH` | `-search` | Disabled | Web search query that should return at least one result |
| `FIRECRAWL_PLAYWRIGHT` | `-playwright` | Disabled | Playwright service base URL, without `/health` |
| `EXPORTER_LISTEN` | `-listen` | `127.0.0.1:9716` (Docker: `:9716`) | HTTP listen address |
| `EXPORTER_INTERVAL` | `-interval` | `5m` | Delay between completed checks and the next attempt |
| `EXPORTER_TIMEOUT` | `-timeout` | `30s` | Request timeout per check |

Keep the listener private. Use HTTPS across untrusted networks and keep credentials out of URLs and flags.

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

## Metrics

| Metric name | Type | Description |
| --- | --- | --- |
| `firecrawl_probe_success` | gauge | Last result, 1 for pass or 0 for fail |
| `firecrawl_probe_http_status_code` | gauge | Endpoint status, not target page status; 0 without a response |
| `firecrawl_probe_duration_seconds` | gauge | Wall time of the last attempt |
| `firecrawl_probe_timestamp_seconds` | gauge | Unix completion time, including failed attempts |
| `firecrawl_probe_runs_total` | counter | Completed attempts since startup |
| `firecrawl_probe_failures_total` | counter | Failed attempts since startup |
| `firecrawl_playwright_active_pages` | gauge | Current page count when available |
| `firecrawl_playwright_max_pages` | gauge | Concurrent page limit when available |

Only `firecrawl_probe_*` metrics carry the bounded `probe` label. No URLs, queries, response text or tokens appear in labels. For a failure ratio, divide `increase(firecrawl_probe_failures_total[1h])` by `increase(firecrawl_probe_runs_total[1h])` rather than counting repeated Prometheus samples.


When `firecrawl_probe_http_status_code{probe="scrape"}` is `200` but `firecrawl_probe_success{probe="scrape"}` is `0`, check the returned Markdown and the target page status. Firecrawl can return a successful HTTP response even if the page is empty or the expected text is missing.

Load [the example alert rules](examples/alerts.yml) via `rule_files`. Adjust the job name and timing thresholds to match your configuration.

## Screenshot

![Firecrawl probes in Grafana](./grafana/screenshot.png)

[More info](./grafana/README.md)

## Development

```sh
go test -race -cover ./...
go vet ./...
promtool check rules examples/alerts.yml
```

The Go tests use local HTTP servers. They need no live Firecrawl instance or API key.
## License

This software is released under the [GPLv3 license](LICENSE).
