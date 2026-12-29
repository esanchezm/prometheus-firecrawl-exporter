# 07 · Detect enabled probes that never report

**P2 · Monitoring gap** · [Index](README.md)

[metrics.go](../metrics.go#L23-L42) creates a sample only after completion. The [stale alert](../examples/alerts.yml#L14-L18) needs an existing timestamp. With `up=1`, a worker that never records its first result has no timestamp to age and no success series to fail. [Grafana](../grafana/README.md#read-the-results) counts completed checks and asks operators to know the configured total. CI checks rule syntax only.

## Work

- [ ] Register `firecrawl_probe_enabled{probe="…"} 1` from the configured checks before starting workers. Omit disabled checks. Keep all existing result metrics absent until the first completion. Update the collector descriptors, README and snapshot tests. Ensure repeated scrapes never initiate requests.
- [ ] Add a separate missing-result rule using the expression below. Use a grace period longer than the first request deadline plus scrape and evaluation delays. A proposed default is 2 minutes for the example's 30-second timeout, 30-second scrape and a 30-second evaluation interval. Document tuning for slower deployments.

  ```promql
  (
    firecrawl_probe_enabled{job="firecrawl"} == 1
    unless on (job, instance, probe)
    firecrawl_probe_timestamp_seconds{job="firecrawl"}
  )
  and on (job, instance) (up{job="firecrawl"} == 1)
  ```

- [ ] Keep the existing stale rule for completed probes. Explain the 660-second threshold as two default interval-plus-timeout cycles. Document the six-minute failure hold as elapsed time and the dashboard's separate 20/30-minute thresholds. Mention that removing one target from discovery while others remain requires an external list of expected targets.
- [ ] Show enabled and pending counts for the selected instance in [grafana.json](../examples/grafana.json). Use zero for a healthy exporter with all checks complete and no sample for an unavailable exporter or an older version lacking the new gauge. Update the import guide.
- [ ] Add `examples/alerts.test.yml` and run `promtool test rules examples/alerts.test.yml` alongside `promtool check rules examples/alerts.yml` in CI. Use the existing pinned Prometheus tool image with the fixtures mounted together.

## Acceptance

Test a first result within grace, one missing worker on only one of two instances, disabled probes, an exporter down, an absent job, sustained failure and recovery, stale timestamps, a restart and changed intervals. Assert alert labels and firing times just before and after each hold. Check the dashboard with readiness alone and all five probes. Passing plus failing plus pending must equal enabled when the exporter is up and reporting the new gauge.
