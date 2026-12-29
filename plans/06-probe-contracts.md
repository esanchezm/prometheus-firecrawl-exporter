# 06 · Make outbound HTTP behavior explicit and testable

**P2 · Test and maintenance gap** · [Index](README.md)

[probe](../probe.go#L20-L104) selects request shape and response decoding in separate switches. Their default path treats an unrecognized kind as a scrape. [checks_test.go](../checks_test.go) checks paths but its JavaScript case supplies no marker. [probe_test.go](../probe_test.go) checks only a subset of the scrape request. The promised 4 MiB boundary, deadline behavior and most request fields have no direct tests.

## Work

1. Add table-driven HTTP tests around current behavior before refactoring. Check exact method, prefixed path, body and headers. Compare decoded JSON objects so field order is irrelevant. Use named fields in [config.checks](../config.go#L149-L165) to prevent transposing five string arguments.

   | Kind | Request assertions |
   | --- | --- |
   | readiness | GET `/v0/health/readiness`, no body |
   | playwright | GET `/health`, no body or bearer header even if a key is supplied |
   | scrape | POST `/v2/scrape`, configured URL, Markdown only, zero max age, `onlyMainContent=false`, no wait |
   | javascript | Same payload plus `waitFor=1000`, marker present and absent cases |
   | search | POST `/v2/search`, unchanged query, limit one and web source only |

2. Check JSON content type on POST and bearer behavior with and without a fake key. Cover 302 and 307 with a second local server that must receive zero calls, non-2xx with a success body, and 204 with no body.
3. Generate valid JSON padded with whitespace to exactly 4 MiB and one byte over. Test a truncated read, malformed JSON, stalled headers and a blocked body after flushing HTTP 200. Assert the observed status as well as success. Bound test waits and release handlers during cleanup.
4. Extract small request and decode helpers. Define the five kinds once, explicitly select scrape and JavaScript, and reject unknown kinds before issuing a request. Retain the shared no-redirect client. Inject a transport into tests where necessary without mutating global state. Keep the existing size bound and avoid retries.

## Acceptance

Run `go test -race -shuffle=on ./...`. Every documented probe has success and failure fixtures. An invalid kind produces zero requests. The boundary cases prove both the limit and preservation of status after headers. Tests require no external services or real credentials.
