# 08 · Cross-compile container binaries and run both images

**P2 · Measured build cost and missing runtime checks** · [Index](README.md)

The [Dockerfile](../Dockerfile) runs the Go compiler on each target platform. [Release](../.github/workflows/release.yml#L35-L57) enables ARM64 emulation, and the [v0.1.0 log](https://github.com/esanchezm/prometheus-firecrawl-exporter/actions/runs/52348305157/job/161909735098) reports 169.2 seconds for the arm64 compile and 21.9 seconds for amd64. This is one observation. [CI](../.github/workflows/ci.yml#L20-L22) cross-builds a Go binary and builds the host image without executing either image.

## Work

- [ ] Run the Go builder on `$BUILDPLATFORM`. Declare `ARG TARGETOS TARGETARCH` inside the build stage and set `GOOS=$TARGETOS GOARCH=$TARGETARCH CGO_ENABLED=0` for compilation. Retain the module download layer and `-trimpath`. Compare stripped and current image sizes before deciding whether to align stripping with [.goreleaser.yaml](../.goreleaser.yaml).
- [ ] Preserve the container-specific `-X main.defaultListen=:9716`, scratch runtime, CA bundle, numeric user, exposed port and exec entrypoint. Keep the binary default at `127.0.0.1:9716` outside containers. Check that [.dockerignore](../.dockerignore) still includes every required build input.
- [ ] Add a read-only CI matrix for `linux/amd64` and `linux/arm64`. Build and load one platform per job. Prefer native runners where available or use QEMU for foreign execution. Keep emulation out of compilation. Share smoke checks with [release staging](04-release.md).
- [ ] Run each image with a read-only root filesystem on an isolated network with a local readiness stub. Query it from the host or a sibling container. Assert HTTP 200 on `/-/healthy`, then poll `/metrics` with a deadline for a passing readiness result. Exercise a listen override, SIGTERM and clean exit. Inspect image user, architecture, certificate file and entrypoint without assuming a shell in scratch.

## Acceptance

Run `docker buildx build --platform linux/amd64,linux/arm64 --output=type=oci,dest=/tmp/firecrawl-images.tar .` on a suitable builder. Verify the index contains one runnable image per target, allowing separate attestation entries. Run the matrix against the two platforms and verify release aliases resolve to the tested digest. Compare cold compile times on the same runner class with the recorded baseline. Record the timings and sizes in the pull request.
