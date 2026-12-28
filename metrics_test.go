package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSnapshot(t *testing.T) {
	m := newMetrics()
	m.record("playwright", result{true, 200, 1, 2}, time.Second)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		m.handler.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		text := w.Body.String()
		if i == 0 && !strings.Contains(text, "firecrawl_playwright_active_pages 1") {
			t.Fatal(text)
		}
		if i == 1 && (strings.Contains(text, "firecrawl_playwright_active_pages") || !strings.Contains(text, `firecrawl_probe_success{probe="playwright"} 0`)) {
			t.Fatal(text)
		}
		m.record("playwright", result{}, time.Second)
	}
}
