package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChecks(t *testing.T) {
	for _, tc := range []struct {
		kind, path, body string
		ok               bool
	}{
		{"readiness", "/v0/health/readiness", `{"status":"ok"}`, true},
		{"readiness", "/v0/health/readiness", `not JSON`, false},
		{"scrape", "/v2/scrape", `{"success":false}`, false},
		{"search", "/v2/search", `{"success":true,"data":{"web":[{"url":"https://example.org"}]}}`, true},
		{"search", "/v2/search", `{"success":true,"data":{}}`, false},
		{"playwright", "/health", `{"status":"healthy","activePages":0,"maxConcurrentPages":2}`, true},
		{"playwright", "/health", `{"status":"healthy"}`, false},
		{"javascript", "/v2/scrape", `{"success":true,"data":{"markdown":"ready"}}`, true},
		{"scrape", "/v2/scrape", `{"success":true,"data":{"markdown":"ready","metadata":{"statusCode":403}}}`, false},
		{"scrape", "/v2/scrape", `{"success":true,"data":{"markdown":"  "}}`, false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || tc.kind == "playwright" && r.Header.Get("Authorization") != "" {
					t.Error("unexpected request")
				}
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			got := probe(context.Background(), check{kind: tc.kind, base: s.URL, key: "test"})
			if got.ok != tc.ok {
				t.Errorf("%+v", got)
			}
		})
	}
}
