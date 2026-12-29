# 05 · Explain probe failures without exposing inputs

**P2 · After [01](01-lifecycle.md) and [03](03-target-status.md)** · [Index](README.md)

[probe.go](../probe.go#L35-L103) discards errors at request construction, transport, body read and decoding. [main.go](../main.go#L51-L54) logs only probe kind and endpoint status. A missing marker, a response over 4 MiB and malformed JSON can all appear as `probe=scrape failed http_status=200`. A deadline and a connection error both appear as status 0 before headers.

## Work

- [ ] Add a small typed set of failure reasons to `result`, with no reason on success. Use named fields for existing result literals, including [metrics_test.go](../metrics_test.go). Centralize failure construction so the endpoint status survives every failure after headers.
- [ ] Classify request construction, timeout, transport, non-2xx, body read, size limit, invalid JSON, unhealthy service, upstream operation failure, target status, empty content, marker mismatch and empty search results. Check the context deadline for errors while reading the body too. Keep parent cancellation out of failure logging.
- [ ] Log one event per failed attempt with probe kind, endpoint status, reason and duration. Use fixed strings for reasons. Exclude raw errors, URLs, payloads, response bodies, markers and keys. Preserve the current metrics and label sets.
- [ ] Add a troubleshooting table to the README mapping each reason to an operator action. Include the distinction between endpoint and target failures.

## Acceptance

Use local handlers and a failing reader to assert the reason and status for each path. Cover timeouts before and after headers. Capture logs using a test logger and assert that distinct sentinel values in URL, query, marker, body and bearer token never appear. A successful follow-up produces no failure event and resets the stored reason. Run `go test -race ./...` and compare exported metric names, types and label keys with the baseline.
