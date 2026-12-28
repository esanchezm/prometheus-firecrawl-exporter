# Firecrawl · Synthetic checks

![Grafana showing the five live Firecrawl checks](screenshot.png)

## Import

1. In Grafana, open **Dashboards → New → Import** and upload [grafana.json](../examples/grafana.json).
2. Select the Prometheus data source that scrapes the exporter. If your scrape job isn't `firecrawl`, change the hidden `job` constant under **Dashboard settings → Variables**.
3. Select one **Exporter**. The selector uses `up` so you can still select a target when the scrape fails.

## Read the results

- **Exporter** shows whether Prometheus can reach `/metrics`. A passing scrape does not mean Firecrawl returned usable content. Check each result alongside the endpoint status: an HTTP 200 can still fail a content check.
- **Passing** and **failing** count only checks that have completed. Compare their sum with the number enabled. Browser usage needs `-playwright`; a full set of slots is a snapshot, not evidence of an outage.
- **Oldest result** warns at 20 minutes and turns red at 30. Adjust both thresholds to your probe interval and timeout. Failed attempts also reset the age.
- **Duration** holds the last observed value between attempts. **Failures** uses a rounded one-hour counter increase, not a count of repeated failed samples. It needs two scrapes and can miss failures before the first sample.

The red scrape failure is historical: the expected text did not match the page on an earlier run. The latest result passed.

The screenshot shows a short live window with the exporter selector cropped out. The dashboard opens on the last three hours.
