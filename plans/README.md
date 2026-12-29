# Exporter improvement plans

Review of `87eddf8` (`v0.1.0`), 28 December 2026. Each linked plan describes proposed work. No implementation changes are included. Priorities reflect impact on operators and the next release.

| Priority | Plan | Outcome | Prerequisite |
| --- | --- | --- | --- |
| P1 | [01 · Server and worker lifecycle](01-lifecycle.md) | No upstream calls on failed startup or false failures on shutdown | None |
| P1 | [02 · Configuration validation](02-configuration.md) | Reject misrouted service URLs and ineffective checks before starting | None |
| P1 | [03 · Target response status](03-target-status.md) | Prevent false passes on invalid page status codes | None |
| P1 | [04 · Release ordering and recovery](04-release.md) | Keep GitHub and GHCR releases consistent and make retries safe | None |
| P2 | [05 · Failure diagnostics](05-diagnostics.md) | Explain failures with bounded, safe log fields | 01, 03 |
| P2 | [06 · HTTP contracts and tests](06-probe-contracts.md) | Lock down payloads, limits, redirects and deadlines | None |
| P2 | [07 · Missing results and alerts](07-monitoring.md) | Distinguish pending probes from disabled ones and test alert timing | None |
| P2 | [08 · Multiarch container builds](08-containers.md) | Reduce ARM64 build time and run both images before release | None |
| P2 | [09 · CI coverage](09-ci.md) | Check supported Go versions, workflow syntax and packaging before tags | None |
| P2 | [10 · Release artifact identity](10-artifacts.md) | Verify installed binaries, image versions and archive contents | None |
| P3 | [11 · Dependency maintenance](11-dependencies.md) | Make changes to build inputs reviewable and repeatable | None |
| P3 | [12 · Working examples](12-examples.md) | Make the JavaScript fixture and deployment examples agree | None |

## Suggested sequence

1. Start with 01–03. They address reproduced failures. Keep the regression tests with each fix. Plan 06 can supply the shared HTTP fixtures first if convenient.
2. Before the next tag, implement 04. Fold in the checks from 08–10 as they land. Run the entire publication path in a dry run before touching public tags.
3. Add 05 and 07 for operators. Schedule 11 and 12 independently. Keep the documentation changes for each feature in that feature's pull request.

## Review baseline

- The [CI run](https://github.com/esanchezm/prometheus-firecrawl-exporter/actions/runs/52347871048) and [release run](https://github.com/esanchezm/prometheus-firecrawl-exporter/actions/runs/52348305157) succeeded. The [release job](https://github.com/esanchezm/prometheus-firecrawl-exporter/actions/runs/52348305157/job/161909735098) uploaded both tarballs and checksums, then pushed the image index under `0.1.0`, `v0.1.0` and `latest`.
- Local Go 1.26.0 checks passed with `go test -race -coverprofile=… ./...` and `go vet ./...`. The test summary reported 87.4% statement coverage. The profile showed 0% for `main` and 100% for `validate`. The latter still accepted invalid configurations. Formatting was clean.
- In a temporary source copy, `go mod tidy -diff` and `go mod verify` passed. Static Linux builds for amd64 and arm64 succeeded with VCS stamping disabled. Only the amd64 binary ran locally. Temporary loopback tests supplied the observations in 01–03.
- The review used local stubs and existing workflow logs. It did not contact a live Firecrawl deployment, execute containers locally, publish artifacts or change workflows. Proposed compatibility policies and acceptance tests are identified in the individual plans.
