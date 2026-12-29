# 03 · Reject invalid target HTTP status codes

**P1 · Reproduced** · [Index](README.md)

[probe.go](../probe.go#L91-L103) decodes the target status into an integer and tests only the upper bound. With endpoint HTTP 200, `success: true` and matching Markdown, a stub returned passing results for target codes `-1`, `0` and `199`. Null and absent values also become zero. Existing [scrape tests](../probe_test.go) deliberately pass responses without metadata.

## Proposed compatibility policy

| Target metadata | Expected result when other conditions pass |
| --- | --- |
| No status or JSON null | Keep accepting as unknown to preserve compatibility |
| Integer 200–399 | Pass, preserving current handling of target redirects |
| Explicit integer below 200 or at least 400 | Fail |
| Wrong type or fractional code | Fail decoding |

This policy concerns the page fetched by Firecrawl. The exporter still requires a 2xx **endpoint** response and must never follow an API redirect. Confirm the unknown-status policy against supported self-hosted fixtures before making missing metadata mandatory.

## Work

- [ ] Decode `metadata.statusCode` as `*int` in the shared scrape and JavaScript response path. Validate present values before accepting the marker. Keep endpoint status in `firecrawl_probe_http_status_code`.
- [ ] Add table-driven cases for missing metadata, missing field, null, negative, 0, 199, 200, 302, 399, 400, 503, a string and a fraction. Exercise both probe kinds with real configured markers. Test empty Markdown and mismatched text independently.
- [ ] Document the chosen boundary and unknown status behavior in the [pass conditions](../README.md#functional-checks). Include the stricter handling of explicit zero in the release notes.

## Acceptance

Run `go test -race ./...`. For an HTTP 200 response carrying target status 0, assert success 0, status gauge 200 and one failed attempt. Repeat with a missing status and matching Markdown to prove compatibility. An API 302 still fails and makes no follow-up request.
