package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSnapshot(t *testing.T) {
	m := newMetrics()
	m.record("playwright", result{ok: true, status: 200, active: 1, capacity: 2}, time.Second)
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

// scrapeMetrics returns the sorted lines of /metrics that start with prefix.
func scrapeMetrics(m *metrics, prefix string) []string {
	w := httptest.NewRecorder()
	m.handler.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	var lines []string
	for line := range strings.Lines(w.Body.String()) {
		if strings.HasPrefix(line, prefix) {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	slices.Sort(lines)
	return lines
}

func TestEnabledBeforeFirstResult(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer s.Close()
	c, err := parseConfig([]string{"-api=" + s.URL, "-search=q"}, envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	m := newMetrics(c.checks()...)
	want := []string{`firecrawl_probe_enabled{probe="readiness"} 1`, `firecrawl_probe_enabled{probe="search"} 1`}
	for range 3 {
		if got := scrapeMetrics(m, "firecrawl_"); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %q", got)
		}
	}
	if calls.Load() != 0 {
		t.Error("scraping sent requests")
	}
	m.record(kindSearch, result{}, time.Second)
	if got := scrapeMetrics(m, "firecrawl_probe_enabled"); !reflect.DeepEqual(got, want) {
		t.Errorf("after a result: %q", got)
	}
}

func TestMetricNames(t *testing.T) {
	m := newMetrics(check{kind: kindPlaywright})
	m.record(kindPlaywright, result{status: 200, active: 1, capacity: 2, reason: reasonUnhealthy}, time.Second)
	want := []string{
		"# TYPE firecrawl_playwright_active_pages gauge",
		"# TYPE firecrawl_playwright_max_pages gauge",
		"# TYPE firecrawl_probe_duration_seconds gauge",
		"# TYPE firecrawl_probe_enabled gauge",
		"# TYPE firecrawl_probe_failures_total counter",
		"# TYPE firecrawl_probe_http_status_code gauge",
		"# TYPE firecrawl_probe_runs_total counter",
		"# TYPE firecrawl_probe_success gauge",
		"# TYPE firecrawl_probe_timestamp_seconds gauge",
	}
	if got := scrapeMetrics(m, "# TYPE"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	for _, line := range scrapeMetrics(m, "firecrawl_") {
		series, _, _ := strings.Cut(line, " ")
		_, labels, _ := strings.Cut(series, "{")
		wantLabels := `probe="playwright"}`
		if strings.HasPrefix(series, "firecrawl_playwright_") {
			wantLabels = ""
		}
		if labels != wantLabels {
			t.Errorf("unexpected labels in %s", series)
		}
	}
}
