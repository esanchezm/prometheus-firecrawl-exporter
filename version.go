package main

import (
	"fmt"
	"io"
	"runtime"
)

// Release and container builds set these with -ldflags -X. The version has no leading v.
var version, revision string

func printVersion(w io.Writer) {
	v, r := version, revision
	if v == "" {
		v = "dev"
	}
	if r == "" {
		r = "unknown"
	}
	fmt.Fprintf(w, "prometheus-firecrawl-exporter %s\nrevision: %s\nplatform: %s/%s\n", v, r, runtime.GOOS, runtime.GOARCH)
}
