# Maintenance

Actions are pinned to full commit IDs and images to multi-platform index digests, each with a readable version next to it. Change both together.

## What Dependabot updates

[dependabot.yml](../.github/dependabot.yml) checks Go modules, workflow actions and the `Dockerfile` every week. Patch updates arrive in one pull request per ecosystem. Minor and major updates come separately, with at most three open pull requests per ecosystem.

Before merging, read the release notes and wait for the `test` job in CI. It builds and runs both platforms and needs no publishing secrets. CI does not run the registry login or `docker/build-push-action`, so check updates to those with a prerelease tag such as `v1.2.0-rc.1`.

## What needs a manual check

Go through this list on the first Monday of each quarter and before each minor or major release. The maintainer preparing the release does it. Update sooner for a security advisory.

- [ ] GoReleaser: `version:` under both `goreleaser-action` steps in `ci.yml` and the one in `release.yml`
- [ ] actionlint: `go install` in `ci.yml`
- [ ] crane: `go install` in `ci.yml` and `CRANE` in `release.yml`
- [ ] promtool image: `PROMETHEUS` in `ci.yml`
- [ ] Python helper image: `helper` in `scripts/smoke-image.sh`
- [ ] Go: see below
- [ ] Dependabot still runs: **Insights → Dependency graph → Dependabot**

To get the digest for an image tag and confirm that it covers `linux/amd64` and `linux/arm64`:

```sh
image=docker.io/library/python:3.14.11-alpine
crane digest "$image"
crane manifest "$image" | jq -r '.manifests[].platform | "\(.os)/\(.architecture)"'
```

Use the digest of the index, not that of a single platform.

## Go versions

| Where | Value | When to change it |
| --- | --- | --- |
| `go` in `go.mod` | Oldest supported version | When the code or a dependency needs a newer one |
| "Go … or newer" in `README.md` | Same minor version as `go.mod` | Together with `go.mod` |
| `Dockerfile` | Exact version and digest | Dependabot proposes it |
| `go-version` in `ci.yml` and `release.yml` | Release minor version, such as `1.27.x` | Together with the minor version in the `Dockerfile` |

Dependabot only changes the `Dockerfile` line for a new Go minor version. Add the workflow changes to the same pull request. `go-version` follows patch releases by itself, so release archives can use a newer patch than the image until the `Dockerfile` is updated.

## Reverting a broken pin

1. Revert the commit that changed the pin with `git revert COMMIT` and open a pull request. Restore the commit ID or digest together with its version comment or tag.
2. Stop Dependabot from proposing the same version again. Add an `ignore` entry to its ecosystem in `dependabot.yml`, and remove it once a fixed version is out:

```yaml
    ignore:
      - dependency-name: docker/setup-buildx-action
        versions: ['4.4.1']
```

3. Repeat the last good snapshot build, from the commit of the last green CI run on `main`:

```sh
good=$(gh run list --workflow ci.yml --branch main --status success --limit 1 --json headSha --jq '.[0].headSha')
git worktree add --detach /tmp/exporter-good "$good"
cd /tmp/exporter-good
goreleaser release --snapshot --clean
scripts/check-archives.sh dist "$(jq -r .version dist/metadata.json)" "$good"
docker buildx build --platform linux/amd64,linux/arm64 --output type=oci,dest=/tmp/exporter-good.tar .
```

Use the GoReleaser version named in that commit's `ci.yml`. If this build fails too, the pin is not the cause. Look at what still moves: the Go patch version and the GitHub runner image.

If a release already went out with the broken pin, follow [Rolling back `latest`](releasing.md#rolling-back-latest).
