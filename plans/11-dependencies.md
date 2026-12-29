# 11 · Make build input updates reviewable

**P3 · Maintenance** · [Index](README.md)

[CI](../.github/workflows/ci.yml) and [release](../.github/workflows/release.yml) reference actions by major version. The [builder](../Dockerfile#L1) uses a moving Go minor tag. GoReleaser and the Prometheus tool image already specify exact versions, and Go dependencies have [go.sum](../go.sum). There is no checked-in update schedule. The release job can write both contents and packages.

## Work

- [ ] Inventory direct workflow actions and image references, including the builder and promtool image. Resolve reviewed releases to full commit IDs for actions and multi-platform index digests for images. Retain human-readable versions alongside pins. Verify both Linux targets before changing a base image.
- [ ] Configure weekly Dependabot updates for Go modules, GitHub Actions and Dockerfile dependencies. Group compatible patch updates by ecosystem, separate major upgrades and cap open requests. Confirm the repository has no conflicting update service first.
- [ ] Track manually embedded versions such as GoReleaser's CLI input and the promtool image in a short maintenance checklist. Keep Go version changes consistent across the module minimum, README, builder, CI and release. Assign a review cadence for references missed by the updater.
- [ ] Keep checks read-only. Move write permissions and registry login to publication steps in dedicated jobs as part of [04](04-release.md). Disable persisted checkout credentials where subsequent Git operations do not require them.

## Acceptance

Validate update configuration and workflow syntax. Review a sample update for each ecosystem and run reusable CI, including both platform builds, with the updated pins. Confirm that fork PRs and automated update PRs require no publishing secrets. Document how to revert a broken pin and repeat the previous successful snapshot build.
