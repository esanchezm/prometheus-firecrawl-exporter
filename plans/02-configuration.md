# 02 · Validate service addresses and meaningful settings

**P1 · Reproduced** · [Index](README.md)

[config.validate](../config.go#L124-L147) treats service bases and page targets alike. [probe](../probe.go#L41) concatenates the endpoint onto the raw base. A local readiness stub observed the following requests.

| Base suffix | Request URI |
| --- | --- |
| `/prefix` | `/prefix/v0/health/readiness` |
| `/prefix?tenant=a` | `/prefix?tenant=a/v0/health/readiness` |
| `/prefix#fragment` | `/prefix` |

The parser also accepted `https://api:65536`, a whitespace-only search query and a single space as the required JavaScript marker. Ordinary prose could satisfy that marker without JavaScript.

## Work

- [ ] Separate service-base validation for `api` and `playwright` from target validation for `scrape-url` and `js-url`. Reject query strings, query delimiters and fragments on service bases. Retain reverse-proxy prefixes, normalize trailing slashes once and preserve escaped path segments. Allow page queries and fragments unchanged.
- [ ] Keep the HTTP(S), hostname and no-userinfo checks. Reject explicit empty or out-of-range destination ports. Cover bracketed IPv6. Keep listen address handling separate so `:9716` and ephemeral test listeners work.
- [ ] Reject nonempty whitespace-only `search`, `expect` and `js-expect`. Preserve significant whitespace in nonblank strings, explicit empty overrides, flag > environment > YAML precedence and the environment-only API key.
- [ ] Identify the offending setting and constraint in errors without echoing raw URLs, queries or tokens. Update [README.md](../README.md#configuration) and both config examples. Call out the stricter checks in release notes.

## Acceptance

Extend [config_test.go](../config_test.go) across all three input sources. Include trailing slash, bare `?`, fragment, IPv6, port boundaries, empty overrides, paired JavaScript settings and a sentinel secret absent from error messages. Use a local server to verify prefixed GET and POST request URIs and unchanged page URLs inside JSON. Run `go test -race ./...`.
