package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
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
