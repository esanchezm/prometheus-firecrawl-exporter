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

You can also [run it in Docker](#docker). Either way, check that it works:

```bash
curl -fsS http://127.0.0.1:9716/-/healthy
curl -fsS http://127.0.0.1:9716/metrics | grep firecrawl_probe_success
```

The first command checks the exporter itself. The second shows `firecrawl_probe_success{probe="readiness"} 1` once Firecrawl has answered. No line yet means that the first check is still running. A 0 means that it failed, and the log [says why](#troubleshooting).

`./prometheus-firecrawl-exporter -version` prints the version, commit and platform. In Docker, append `-version` to the image name. Builds from source report `dev` and `unknown`.

### Docker

Inside a container, `127.0.0.1` is the container itself. Join the network of your Firecrawl deployment and use its service name in `FIRECRAWL_API`. These examples assume the network `firecrawl_backend` and the service `api`:

```bash
docker run --rm \
    --network firecrawl_backend \
    -e FIRECRAWL_API=http://api:3002 \
    -p 127.0.0.1:9716:9716 \
    ghcr.io/esanchezm/prometheus-firecrawl-exporter:latest
```

`-p 127.0.0.1:9716:9716` makes the exporter reachable only from the host. A Prometheus container on the same network can use the exporter's container name instead and needs no `-p`.

To keep the settings in a file, copy [config.env.example](config.env.example) to `config.env`, set `FIRECRAWL_API` and replace the `-e` line with `--env-file config.env`. Docker takes the text after `=` literally, so do not quote it. A shell needs the quotes:

| Where | Value with spaces |
| --- | --- |
| Docker env file | `FIRECRAWL_JS_EXPECT=Browser check passed` |
| Shell | `export FIRECRAWL_JS_EXPECT='Browser check passed'` |

Or copy [config.yml.example](config.yml.example) to `config.yml` and mount it. The exporter runs as UID 65532, which must be able to read the file. Environment variables override it, as `FIRECRAWL_API` does here:

```bash
chmod 644 config.yml
docker run --rm \
    --network firecrawl_backend \
    -v "$PWD/config.yml:/config.yml:ro" \
    -e FIRECRAWL_API=http://api:3002 \
    -p 127.0.0.1:9716:9716 \
    ghcr.io/esanchezm/prometheus-firecrawl-exporter:latest -config /config.yml
```

On a host with SELinux, such as Fedora, use `:ro,Z`.

If Firecrawl needs an API key, export `FIRECRAWL_API_KEY` in the shell or let your secret manager set it, then add `-e FIRECRAWL_API_KEY` without a value. Docker copies it from the environment, so it stays out of files and the command line.

### Verify a download

Release files and image tags with no `v` match the version that `-version` prints. The Git tag has a leading `v`, and images also have a tag with it. For version 1.2.0 on amd64:

```bash
base=https://github.com/esanchezm/prometheus-firecrawl-exporter/releases/download/v1.2.0
file=prometheus-firecrawl-exporter_1.2.0_linux_amd64.tar.gz
curl -fLO "$base/$file" -fLO "$base/checksums.txt"
sha256sum --check --ignore-missing checksums.txt
tar -xzf "$file"
./prometheus-firecrawl-exporter -version
```

Each release also has an `image.json` with the digest of its container image. Releases up to 0.1.0 have neither `image.json` nor `-version`.

### Prometheus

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

`FIRECRAWL_API` and `FIRECRAWL_PLAYWRIGHT` accept a reverse-proxy path such as `https://proxy.example/firecrawl`, but no query string or fragment. Page URLs may contain both. Every URL needs HTTP or HTTPS, a hostname, no credentials and, if given, a port from 1 to 65535. The search query and expected texts cannot consist only of whitespace. Set an optional value to an empty string to override a lower-priority source.

Keep the listener private. Use HTTPS across untrusted networks and keep credentials out of URLs and flags.

### Functional checks

Each functional check makes Firecrawl do real work, which may cost credits, search queries or proxy traffic. At five-minute intervals, three checks can make up to 864 calls per day per replica, excluding readiness.

Use small pages you control. For the JavaScript check, host [this fixture](examples/render.html). Replace the example URLs before starting:

```sh
./prometheus-firecrawl-exporter \
  -api http://127.0.0.1:3002 \
  -scrape-url https://example.org/canary -expect 'Static check passed' \
  -js-url https://example.org/render -js-expect 'Browser check passed' \
  -search 'Prometheus monitoring' \
  -interval 5m -timeout 30s
```

Two separate connections must work. The exporter calls the Firecrawl API at `-api`, and Firecrawl then opens the page at `-scrape-url` or `-js-url`. The exporter never opens these pages, so their URLs must be reachable from the Firecrawl containers. Opening one in your browser does not prove that. If `readiness` passes and `javascript` fails, check the second connection.

After a few seconds, `/metrics` should contain `firecrawl_probe_success{probe="javascript"} 1`.

To turn off a check that is set in YAML, override both of its settings with empty values. Clearing only the URL is an error, because the expected text then has no page:

```sh
FIRECRAWL_JS_URL= FIRECRAWL_JS_EXPECT= ./prometheus-firecrawl-exporter -config config.yml
```

Each probe starts immediately and waits one interval after completion. Probes run independently, never overlap with themselves and do not retry. Prometheus reads the latest completed results from memory; scraping more often does not create extra requests. Until its first result, a probe has only the `firecrawl_probe_enabled` series.

| `probe` | Endpoint | Pass condition after HTTP 2xx |
| --- | --- | --- |
| `readiness` | GET `/v0/health/readiness` | `status` is `ok` |
| `scrape` | POST `/v2/scrape` | Successful response, nonempty Markdown, optional case-sensitive substring, target page status 200–399 or not reported |
| `javascript` | POST `/v2/scrape` | Same as scrape, with a 1 s wait and a mandatory rendered marker |
| `search` | POST `/v2/search` | Successful response with a nonempty URL in the first web result |
| `playwright` | GET `/health` on `-playwright` | Healthy status, nonnegative active count and positive page limit |

The target page status comes from `metadata.statusCode` in the Firecrawl response. A missing or null status is treated as unknown and does not fail the probe. An explicit status below 200, including 0, or from 400 upwards does. So does a status that is not an integer.

Both extraction probes send `maxAge: 0`. The JavaScript marker must appear only after JavaScript executes. Success does not identify which browser engine ran. Search intentionally treats zero hits as failure: choose a stable query. Responses over 4 MiB, redirects from the API, timeouts and malformed JSON fail the probe.

## Metrics

| Metric name | Type | Description |
| --- | --- | --- |
| `firecrawl_probe_enabled` | gauge | Always 1 for each configured probe, even before its first result |
| `firecrawl_probe_success` | gauge | Last result, 1 for pass or 0 for fail |
| `firecrawl_probe_http_status_code` | gauge | Endpoint status, not target page status; 0 without a response |
| `firecrawl_probe_duration_seconds` | gauge | Wall time of the last attempt |
| `firecrawl_probe_timestamp_seconds` | gauge | Unix completion time, including failed attempts |
| `firecrawl_probe_runs_total` | counter | Completed attempts since startup |
| `firecrawl_probe_failures_total` | counter | Failed attempts since startup |
| `firecrawl_playwright_active_pages` | gauge | Current page count when available |
| `firecrawl_playwright_max_pages` | gauge | Concurrent page limit when available |

Only `firecrawl_probe_*` metrics carry the bounded `probe` label. No URLs, queries, response text or tokens appear in labels. For a failure ratio, divide `increase(firecrawl_probe_failures_total[1h])` by `increase(firecrawl_probe_runs_total[1h])` rather than counting repeated Prometheus samples.

### Alerts

Load [the example alert rules](examples/alerts.yml) via `rule_files`. They assume the job name `firecrawl`, the default interval and timeout, and 30-second scrapes and rule evaluations. Adjust them if yours differ:

| Alert | Fires when | Timing |
| --- | --- | --- |
| `FirecrawlExporterDown` | Prometheus cannot scrape the exporter, or the job has no targets | 2 minutes |
| `FirecrawlProbeFailed` | The latest result is a failure | 6 minutes of elapsed time, not a number of failed attempts. With the defaults that usually spans two attempts |
| `FirecrawlProbeMissing` | An enabled probe has no result since the exporter started | 2 minutes. Keep it above the timeout plus one scrape and one evaluation interval |
| `FirecrawlProbeStale` | The last result is older than 660 seconds | 1 more minute. The threshold is two cycles of interval plus timeout: 2 × (300 + 30). Raise it for longer intervals |

If one target disappears from service discovery while others remain, none of these rules notices. Detecting that needs a list of expected targets outside the exporter.

## Troubleshooting

Each failed attempt writes one log line, with no URLs, queries, page text or keys:

```
probe=scrape failed http_status=200 reason=marker_mismatch duration=1.204s
```

`http_status` is the status of the Firecrawl or Playwright endpoint, or 0 if there was no response. It is not the status of the scraped page: Firecrawl can answer 200 for a page that returned 403.

| `reason` | What to do |
| --- | --- |
| `timeout` | Check the load on Firecrawl, or raise `-timeout`. A nonzero status means the response started but did not finish |
| `connection_error` | Check the service address, DNS, network and TLS certificate |
| `http_status` | Check the endpoint status: 401 or 403 suggests the API key, 404 the base URL, 5xx the Firecrawl logs. Redirects are not followed, so configure the final address |
| `body_read_error` | The connection broke during the response. Check the proxy and the Firecrawl logs |
| `body_too_large` | The response exceeds 4 MiB. Use a smaller page |
| `invalid_json` | Something other than Firecrawl may be answering, such as a proxy login page. Check the base URL |
| `unhealthy` | The readiness or Playwright endpoint reports a problem or lacks the expected fields. Check that service's logs |
| `upstream_error` | Firecrawl answered 2xx but reported that the operation failed. Check its logs |
| `target_status` | The scraped page returned an error status. Open the page from the Firecrawl network and check whether it blocks Firecrawl |
| `empty_content` | Firecrawl extracted no text. Check the page and whether it needs JavaScript |
| `marker_mismatch` | The page has text but not the expected one. Compare it with `-expect` or `-js-expect`, including case |
| `no_results` | Search found nothing. Check the search backend and try a more common query |
| `invalid_request` | The exporter could not build the request. Please report it as a bug |

## Screenshot

![Firecrawl probes in Grafana](./grafana/screenshot.png)

[More info](./grafana/README.md)

## Development

```sh
gofmt -l .
go mod tidy -diff
go vet ./...
go test -race -shuffle=on -cover ./...
scripts/check-dashboard.sh
promtool check rules examples/alerts.yml
promtool test rules examples/alerts.test.yml
```

To test the container, build it and pass the image to the smoke test. Set `CONTAINER_ENGINE=podman` if you don't use Docker:

```sh
docker buildx build --load -t firecrawl-exporter:test .
scripts/smoke-image.sh firecrawl-exporter:test
```

The Go tests use local HTTP servers. They need no live Firecrawl instance or API key.

See the [release runbook](https://github.com/esanchezm/prometheus-firecrawl-exporter/blob/main/docs/releasing.md) for publishing, retrying and rolling back a version, the [maintenance checklist](https://github.com/esanchezm/prometheus-firecrawl-exporter/blob/main/docs/maintenance.md) for updating pinned versions, and [CHANGELOG.md](CHANGELOG.md) for upgrade notes.

## License

This software is released under the [GPLv3 license](LICENSE).
