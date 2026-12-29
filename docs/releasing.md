# Releasing

Move the entries under "Unreleased" in [CHANGELOG.md](../CHANGELOG.md) to a heading for the new version and merge that to `main`. Then tag the commit:

```sh
git tag -a v1.2.0 -m 'Short description'
git push origin v1.2.0
```

Tags must look like `v1.2.0` or `v1.2.0-rc.1`. Anything else, including build metadata such as `v1.2.0+build`, fails before a job with write access starts.

## What the workflow does

1. `validate` and `ci` check the tag and the code.
2. `draft` creates a draft GitHub release and verifies its archives and checksums, and runs both binaries. `promote` later requires the same `checksums.txt`.
3. `image` pushes both platforms as `staging-<commit>`.
4. `smoke` runs the image on amd64 and arm64.
5. `promote` records the digest in the draft as `image.json`, points `1.2.0` and `v1.2.0` at it, publishes the release and updates `latest`.

`latest` and the default GitHub release only change for the newest stable version. Prereleases and older versions leave both alone.

## Retrying

Use **Re-run failed jobs** or **Re-run all jobs** on the workflow run. Do not delete or move the tag.

| State | What a retry does |
| --- | --- |
| Draft with missing files and no `image.json` | Replaces the draft |
| Complete draft, no `image.json` | Keeps the release files. Running all jobs builds and tests the image again |
| Draft with an interrupted `image.json` upload | Deletes the empty file and uploads it again |
| Draft with `image.json`, some version tags missing | Reuses the recorded digest and adds the missing tags |
| Published release, `latest` not updated | Updates `latest` without building anything |
| Everything done | Changes nothing |

GitHub keeps one waiting job per concurrency group. If several releases overlap, a waiting `promote` job may be canceled. Re-run it.

### When it stops on a conflict

The workflow refuses to continue if the Git tag has moved, a checksum does not match, `checksums.txt` changed after it was verified, `image.json` names another digest or repository, the image was built for another version or a version tag already points to a different image. Find out why before changing anything. If the version was already published, leave it as it is and release a new patch version. Never move a published version tag.

## Checking a release

These commands need `gh`, `jq` and [`crane`](https://github.com/google/go-containerregistry/tree/main/cmd/crane).

```sh
export TAG=v1.2.0
export GITHUB_REPOSITORY=esanchezm/prometheus-firecrawl-exporter
export IMAGE=ghcr.io/$GITHUB_REPOSITORY

gh release view "$TAG" -R "$GITHUB_REPOSITORY" --json isDraft,isPrerelease,assets
gh release download "$TAG" -R "$GITHUB_REPOSITORY" -p image.json -O - | jq -r .digest
for t in "$TAG" "${TAG#v}" latest; do echo "$t $(crane digest "$IMAGE:$t")"; done

# Checksums, archive contents and the commit each binary was built from
scripts/release.sh assets "$TAG" "$(git rev-parse "$TAG^{commit}")"
```

## Rolling back `latest`

Each release that replaces `latest` stores the digest it replaced in `previous-latest.json`. Log in to GHCR with a token that can write packages, then:

```sh
digest=$(gh release download "$TAG" -R "$GITHUB_REPOSITORY" -p previous-latest.json -O - | jq -r .digest)
crane tag "$IMAGE@$digest" latest
gh release edit PREVIOUS_TAG -R "$GITHUB_REPOSITORY" --latest
```

Re-running the workflow of the newest version moves `latest` forward again. Follow up with a patch release.

## Testing changes to the release process

`scripts/test-release.sh` runs `release.sh` against a temporary registry and a simulated GitHub. It covers the retries and conflicts above. `scripts/smoke-image.sh IMAGE` tests a local image and never pulls. Add `--pull` to test an `IMAGE@DIGEST` from a registry. CI runs both without write access.

`scripts/check-archives.sh DIR VERSION COMMIT` checks the archives that GoReleaser built. The release uses the same script. To try it on a clean checkout:

```sh
goreleaser release --snapshot --clean
scripts/check-archives.sh dist "$(jq -r .version dist/metadata.json)" "$(git rev-parse HEAD)"
```

It runs the binary for your machine. Set `RUN_ARCHES="amd64 arm64"` to run both, which needs QEMU.

Binaries, images and image labels carry the version without the leading `v`. Git tags have it.
