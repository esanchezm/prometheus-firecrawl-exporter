# 10 · Identify and verify shipped binaries and archives

**P2 · Release verification gap** · [Index](README.md)

[GoReleaser](../.goreleaser.yaml) already ships Linux amd64 and arm64 archives plus SHA-256 checksums. The [Dockerfile](../Dockerfile) builds the executable independently with a different default listener. [parseConfig](../config.go#L37-L57) exposes help but no version command. Operators cannot easily correlate a running binary with the corresponding image, and release packaging has no content test.

## Work

- [ ] Add a `-version` path that prints version, revision and OS/architecture, then exits successfully without loading YAML, binding a port or making requests. Provide explicit development defaults when build metadata is absent. Keep `-version` out of the YAML and environment setting lists.
- [ ] Pass the same normalized version and commit into both builds through Go linker variables. Include the container listener override in the same linker invocation. Match the image version and revision labels and document the expected leading `v` convention.
- [ ] Add a script that runs against a GoReleaser snapshot output directory. Verify checksums, discover both archives, unpack into separate temporary directories and inspect the architecture of each executable. Assert executable mode, README, license, logo, both config examples, alert rules, dashboard JSON, render fixture and Grafana guide and screenshot. Check relative documentation links and reject accidental local config or environment files.
- [ ] Run each binary's version and help on a compatible runner or under emulation. Compare version output with the matching image. Check listener defaults separately. Reuse this script in [CI](09-ci.md) and against staged release assets in [04](04-release.md).
- [ ] Document downloading the matching archive and checksum file, verifying the selected archive, and inspecting the running version. Record the image index digest alongside each release.

## Acceptance

Run `goreleaser release --snapshot --clean` in a disposable checkout, then run the archive checks there. A missing fixture, changed archive byte or swapped architecture must fail the checks. With an invalid configuration path, `-version` still exits 0 without a request. Verify both release binaries and both images identify the same source revision while retaining their intended listener defaults.
