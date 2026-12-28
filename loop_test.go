package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeLoopRetriesAndStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Redirect(w, r, "/unexpected", http.StatusFound)
			return
		}
		if r.URL.Path != "/v0/health/readiness" {
			t.Error("followed redirect")
		}
		cancel()
	}))
	defer upstream.Close()
	m := newMetrics()
	m.loop(ctx, check{kind: "readiness", base: upstream.URL}, time.Millisecond, time.Second)
	if calls.Load() != 2 {
		t.Fatalf("got %d requests", calls.Load())
	}
	for range 2 {
		w := httptest.NewRecorder()
		m.handler.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		for _, counter := range []string{"runs", "failures"} {
			want := fmt.Sprintf(`firecrawl_probe_%s_total{probe="readiness"} 2`, counter)
			if !strings.Contains(w.Body.String(), want) {
				t.Fatalf("missing %s", want)
			}
		}
	}
}
