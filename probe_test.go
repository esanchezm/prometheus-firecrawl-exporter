package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestScrape(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["maxAge"] != float64(0) || r.URL.Path != "/v2/scrape" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("invalid request")
		}
		fmt.Fprint(w, `{"success":true,"data":{"markdown":"Example Domain"}}`)
	}))
	defer s.Close()
	for _, tc := range []struct {
		marker string
		ok     bool
	}{{"Example", true}, {"missing", false}} {
		result := probe(context.Background(), check{kind: "scrape", base: s.URL, key: "test", target: "https://example.com", marker: tc.marker})
		if result.ok != tc.ok {
			t.Errorf("%s: %+v", tc.marker, result)
		}
	}
}

func TestTargetStatus(t *testing.T) {
	const passing = `"markdown":"before ready after"`
	for _, tc := range []struct {
		name, data string
		ok         bool
	}{
		{"missing metadata", passing, true},
		{"null metadata", passing + `,"metadata":null`, true},
		{"missing field", passing + `,"metadata":{"title":"x"}`, true},
		{"null", passing + `,"metadata":{"statusCode":null}`, true},
		{"negative", passing + `,"metadata":{"statusCode":-1}`, false},
		{"0", passing + `,"metadata":{"statusCode":0}`, false},
		{"199", passing + `,"metadata":{"statusCode":199}`, false},
		{"200", passing + `,"metadata":{"statusCode":200}`, true},
		{"302", passing + `,"metadata":{"statusCode":302}`, true},
		{"399", passing + `,"metadata":{"statusCode":399}`, true},
		{"400", passing + `,"metadata":{"statusCode":400}`, false},
		{"503", passing + `,"metadata":{"statusCode":503}`, false},
		{"string", passing + `,"metadata":{"statusCode":"200"}`, false},
		{"fraction", passing + `,"metadata":{"statusCode":200.5}`, false},
		{"empty markdown", `"markdown":" ","metadata":{"statusCode":200}`, false},
		{"mismatched text", `"markdown":"Ready","metadata":{"statusCode":200}`, false},
	} {
		for _, kind := range []string{"scrape", "javascript"} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					fmt.Fprintf(w, `{"success":true,"data":{%s}}`, tc.data)
				}))
				defer s.Close()
				got := probe(t.Context(), check{kind: kind, base: s.URL, target: "https://example.com", marker: "ready"})
				if got.ok != tc.ok || got.status != 200 {
					t.Errorf("got %+v", got)
				}
			})
		}
	}
}

func TestTargetStatusMetrics(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"markdown":"ready","metadata":{"statusCode":0}}}`)
	}))
	defer s.Close()
	m := newMetrics()
	m.record("scrape", probe(t.Context(), check{kind: "scrape", base: s.URL, marker: "ready"}), time.Second)
	w := httptest.NewRecorder()
	m.handler.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{
		`firecrawl_probe_success{probe="scrape"} 0`,
		`firecrawl_probe_http_status_code{probe="scrape"} 200`,
		`firecrawl_probe_runs_total{probe="scrape"} 1`,
		`firecrawl_probe_failures_total{probe="scrape"} 1`,
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestScrapeRedirect(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer s.Close()
	got := probe(t.Context(), check{kind: "scrape", base: s.URL, marker: "ready"})
	if got.ok || got.status != http.StatusFound || calls.Load() != 1 {
		t.Errorf("got %+v after %d requests", got, calls.Load())
	}
}
