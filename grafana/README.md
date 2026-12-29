# Firecrawl · Synthetic checks

![Grafana showing the five live Firecrawl checks](screenshot.png)

## Import

1. In Grafana, open **Dashboards → New → Import** and upload [grafana.json](../examples/grafana.json).
2. Select the Prometheus data source that scrapes the exporter. If your scrape job isn't `firecrawl`, change the hidden `job` constant under **Dashboard settings → Variables**.
3. Select one **Exporter**. The selector uses `up` so you can still select a target when the scrape fails.

## Read the results

- **Exporter** shows whether Prometheus can reach `/metrics`. A passing scrape does not mean Firecrawl returned usable content. Check each result alongside the endpoint status: an HTTP 200 can still fail a content check.
- **Enabled** is the number of configured checks. **Passing**, **failing** and **pending** add up to it. A check is pending until its first result after the exporter starts; if it stays there for more than a couple of minutes, look at the exporter log.
- **Enabled** and **pending** show no data if the exporter is down or older than the `firecrawl_probe_enabled` metric.
- Browser usage needs `-playwright`; a full set of slots is a snapshot, not evidence of an outage.
- **Oldest result** warns at 20 minutes and turns red at 30. Adjust both thresholds to your probe interval and timeout. They are separate from the 11-minute threshold in the example alert. Failed attempts also reset the age.
- **Duration** holds the last observed value between attempts. **Failures** uses a rounded one-hour counter increase, not a count of repeated failed samples. It needs two scrapes and can miss failures before the first sample.

The red scrape failure is historical: the expected text did not match the page on an earlier run. The latest result passed.

The screenshot predates the enabled and pending panels. It shows a short live window with the exporter selector cropped out. The dashboard opens on the last three hours.
