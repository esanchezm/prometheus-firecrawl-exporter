# 04 · Make releases recoverable across GitHub and GHCR

**P1 · Risk before the next release** · [Index](README.md)

[release.yml](../.github/workflows/release.yml#L27-L57) runs GoReleaser before logging into GHCR or building the images. The [v0.1.0 job](https://github.com/esanchezm/prometheus-firecrawl-exporter/actions/runs/52348305157/job/161909735098) uploaded GitHub assets around 17:33:49 UTC and finished pushing `latest` around 17:37:25. Both succeeded. A registry failure during that gap could leave users with a published release and missing images. The `v*` trigger also admits non-version tags.

## Work

1. **Validate without write access.** Keep reusable CI. Validate the complete tag against the supported SemVer subset before any publishing action. Proposed formats are `vMAJOR.MINOR.PATCH` and an optional prerelease suffix. Reject build metadata until the mapping to container tags is defined. Test malformed tags, too-long tags and prereleases.
2. **Stage artifacts.** Configure [GoReleaser](../.goreleaser.yaml) to create a draft. Verify archive contents and checksums. Push both platforms under a staging reference tied to the commit and capture the index digest. Check platform coverage and smoke-test the staged image. Keep publishing credentials confined to jobs that need them.
3. **Promote verified outputs.** Point both version aliases at the tested digest, verify them, then publish the draft with the appropriate prerelease flag. Explicitly suppress automatic `latest` tagging during staging and version promotion. Update `latest` only for a newer stable release. Serialize final promotion and recheck version ordering immediately before updating shared aliases. Prevent an older backfill from replacing a newer stable default on GitHub too.
4. **Resume by state.** Document a retry path for an existing draft, a partially tagged image and a published release awaiting `latest`. Check the tag's commit, recorded digest and asset checksums before reusing outputs. Stop on conflicts. Keep a record of the previous stable digest for rollback. Never move a published version tag to repair an unrelated build.

## Acceptance

Exercise the following cases with a temporary registry and simulated GitHub release operations. Keep PR runs read-only and use fixture tags.

| Case | Expected outcome |
| --- | --- |
| `vnext`, `v1.2`, unsupported metadata | No write steps |
| `v1.2.0-rc.1` | Prerelease and both version aliases, stable defaults unchanged |
| Registry failure after draft creation | Draft remains unpublished, retry reuses verified assets |
| Failure after publishing but before updating `latest` | Retry completes the missing promotion without rebuilding |
| Older stable tag finishes last | Both releases exist, newer stable remains the default |

Add a short release runbook covering these states and verification commands. Link it from the development section. Plans [08](08-containers.md) and [10](10-artifacts.md) provide additional checks for the staged outputs.
