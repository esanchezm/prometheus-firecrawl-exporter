# 12 · Make the example deployment reproducible

**P3 · Documentation mismatch** · [Index](README.md)

[config.env.example](../config.env.example#L12-L13) and [config.yml.example](../config.yml.example#L12-L13) suggest `rendered-marker`. The [HTML fixture](../examples/render.html) joins three words to display `Browser check passed`, which is also the [README example](../README.md#functional-checks). Enabling the sample settings and hosting the supplied page would fail the marker check. The env-file example also defaults to loopback, which addresses the exporter container itself on an ordinary bridge network.

## Work

1. Use `Browser check passed` consistently in both examples, preserving the split strings in the fixture. Show Docker env-file syntax and a separate quoted shell export for the value with spaces. Use the same placeholder route for the hosted page in all three examples.
2. Keep readiness as the only default check. Explain how to replace loopback with the Firecrawl service name when containers share a network. Show a read-only YAML mount readable by UID 65532, an explicit `-config` path, an environment override and a loopback-only host port mapping. Keep keys out of files and command-line values.
3. Add a short verification sequence for exporter health, first readiness result and optional JavaScript success. Distinguish the exporter-to-API path from the Firecrawl-to-fixture path. Explain the cost of enabling functional checks and how to disable paired options inherited from YAML.
4. Extend [config_test.go](../config_test.go) to check active defaults from both examples and a version with the optional blocks enabled. Compare expected probe kinds and marker text. Test that the literal marker is absent in unrendered HTML and verify the rendered page once in a browser.

## Acceptance

Follow the native and container examples with a local stub, checking that the default run sends readiness only and that optional request payloads match the examples. Confirm the fixture displays the expected text with JavaScript enabled and retains its waiting message with JavaScript disabled. Run `go test -race ./...` and verify all documentation links from an extracted release archive.
