package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRequests(t *testing.T) {
	type object = map[string]any
	scrape := object{"url": "https://example.com/?a=1#b", "formats": []any{"markdown"}, "maxAge": 0., "onlyMainContent": false}
	javascript := object{"url": "https://example.com/?a=1#b", "formats": []any{"markdown"}, "maxAge": 0., "onlyMainContent": false, "waitFor": 1000.}
	for _, tc := range []struct {
		kind, target, method, uri string
		body                      object
		bearer                    bool
	}{
		{kindReadiness, "", "GET", "/prefix/v0/health/readiness", nil, true},
		{kindPlaywright, "", "GET", "/prefix/health", nil, false},
		{kindScrape, "https://example.com/?a=1#b", "POST", "/prefix/v2/scrape", scrape, true},
		{kindJavaScript, "https://example.com/?a=1#b", "POST", "/prefix/v2/scrape", javascript, true},
		{kindSearch, ` "a" & b `, "POST", "/prefix/v2/search", object{"query": ` "a" & b `, "limit": 1., "sources": []any{"web"}}, true},
	} {
		for _, key := range []string{"", "fake-key"} {
			t.Run(tc.kind+"/key="+key, func(t *testing.T) {
				calls := 0
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					raw, _ := io.ReadAll(r.Body)
					var body object
					if len(raw) > 0 {
						if err := json.Unmarshal(raw, &body); err != nil {
							t.Error(err)
						}
					}
					if r.Method != tc.method || r.RequestURI != tc.uri || !reflect.DeepEqual(body, tc.body) {
						t.Errorf("got %s %s %s", r.Method, r.RequestURI, raw)
					}
					var wantType, wantAuth []string
					if tc.body != nil {
						wantType = []string{"application/json"}
					}
					if tc.bearer && key != "" {
						wantAuth = []string{"Bearer " + key}
					}
					if got := r.Header["Content-Type"]; !reflect.DeepEqual(got, wantType) {
						t.Errorf("content type %q", got)
					}
					if got := r.Header["Authorization"]; !reflect.DeepEqual(got, wantAuth) {
						t.Errorf("authorization %q", got)
					}
				}))
				defer s.Close()
				probe(t.Context(), check{kind: tc.kind, base: s.URL + "/prefix", key: key, target: tc.target})
				if calls != 1 {
					t.Errorf("sent %d requests", calls)
				}
			})
		}
	}
}

func TestResponses(t *testing.T) {
	const ready = `{"success":true,"data":{"markdown":"a ready b"}}`
	for _, tc := range []struct {
		name, kind string
		status     int
		body       string
		want       reason // Empty for a pass.
	}{
		{"ok", kindReadiness, 200, `{"status":"ok"}`, ""},
		{"degraded", kindReadiness, 200, `{"status":"degraded"}`, reasonUnhealthy},
		{"malformed", kindReadiness, 200, `not JSON`, reasonJSON},
		{"no content", kindReadiness, 204, "", reasonJSON},
		{"other 2xx", kindReadiness, 201, `{"status":"ok"}`, ""},
		{"error with passing body", kindReadiness, 503, `{"status":"ok"}`, reasonHTTPStatus},

		{"ok", kindPlaywright, 200, `{"status":"healthy","activePages":0,"maxConcurrentPages":2}`, ""},
		{"unhealthy", kindPlaywright, 200, `{"status":"down","activePages":1,"maxConcurrentPages":2}`, reasonUnhealthy},
		{"missing counts", kindPlaywright, 200, `{"status":"healthy"}`, reasonUnhealthy},
		{"negative pages", kindPlaywright, 200, `{"status":"healthy","activePages":-1,"maxConcurrentPages":2}`, reasonUnhealthy},
		{"no capacity", kindPlaywright, 200, `{"status":"healthy","activePages":0,"maxConcurrentPages":0}`, reasonUnhealthy},
		{"wrong type", kindPlaywright, 200, `{"status":"healthy","activePages":"1","maxConcurrentPages":2}`, reasonJSON},

		{"ok", kindScrape, 200, ready, ""},
		{"operation failed", kindScrape, 200, `{"success":false,"error":"x"}`, reasonUpstream},
		{"target error", kindScrape, 200, `{"success":true,"data":{"markdown":"ready","metadata":{"statusCode":403}}}`, reasonTarget},
		{"blank", kindScrape, 200, `{"success":true,"data":{"markdown":" \n"}}`, reasonEmpty},
		{"no marker", kindScrape, 200, `{"success":true,"data":{"markdown":"Ready"}}`, reasonMarker},
		{"truncated JSON", kindScrape, 200, ready[:20], reasonJSON},
		{"error with passing body", kindScrape, 402, ready, reasonHTTPStatus},

		{"marker present", kindJavaScript, 200, ready, ""},
		{"marker absent", kindJavaScript, 200, `{"success":true,"data":{"markdown":"loading"}}`, reasonMarker},

		{"ok", kindSearch, 200, `{"success":true,"data":{"web":[{"url":"https://example.org"}]}}`, ""},
		{"no data", kindSearch, 200, `{"success":true,"data":{}}`, reasonNoResults},
		{"no hits", kindSearch, 200, `{"success":true,"data":{"web":[]}}`, reasonNoResults},
		{"blank URL", kindSearch, 200, `{"success":true,"data":{"web":[{"url":" "}]}}`, reasonNoResults},
		{"operation failed", kindSearch, 200, `{"success":false}`, reasonUpstream},
		{"malformed", kindSearch, 200, `[]`, reasonJSON},
	} {
		t.Run(tc.kind+"/"+tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			got := probe(t.Context(), check{kind: tc.kind, base: s.URL, marker: "ready"})
			if got.ok != (tc.want == "") || got.reason != tc.want || got.status != tc.status {
				t.Errorf("got %+v, want reason %q", got, tc.want)
			}
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var followed atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Add(1) }))
	defer other.Close()
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
		s := httptest.NewServer(http.RedirectHandler(other.URL, status))
		for _, kind := range []string{kindReadiness, kindPlaywright, kindScrape, kindJavaScript, kindSearch} {
			got := probe(t.Context(), check{kind: kind, base: s.URL, key: "fake-key"})
			if got.ok || got.status != status || got.reason != reasonHTTPStatus {
				t.Errorf("%s %d: %+v", kind, status, got)
			}
		}
		s.Close()
	}
	if n := followed.Load(); n != 0 {
		t.Errorf("followed %d redirects", n)
	}
}

func TestMalformedRedirectKeepsStatus(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/bad%ZZ")
			w.WriteHeader(status)
		}))
		for _, kind := range []string{kindReadiness, kindPlaywright, kindScrape, kindJavaScript, kindSearch} {
			if got := probe(t.Context(), check{kind: kind, base: s.URL}); got != (result{status: status, reason: reasonHTTPStatus}) {
				t.Errorf("%s %d: %+v", kind, status, got)
			}
		}
		s.Close()
	}
}

func TestResponseSizeLimit(t *testing.T) {
	const body = `{"status":"ok"}`
	for _, tc := range []struct {
		size int
		want reason
	}{{4 << 20, ""}, {4<<20 + 1, reasonBodySize}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, body)
			w.Write(bytes.Repeat([]byte(" "), tc.size-len(body)))
		}))
		got := probe(t.Context(), check{kind: kindReadiness, base: s.URL})
		if got.ok != (tc.want == "") || got.reason != tc.want || got.status != 200 {
			t.Errorf("%d bytes: %+v", tc.size, got)
		}
		s.Close()
	}
}

func TestDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name   string
		flush  bool
		status int
	}{{"before headers", false, 0}, {"after headers", true, 200}} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.flush {
					io.WriteString(w, `{"status":`)
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
				case <-time.After(testDeadline):
				}
			}))
			defer s.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			got := probe(ctx, check{kind: kindReadiness, base: s.URL})
			if got.ok || got.status != tc.status || got.reason != reasonTimeout {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestTruncatedBody(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, `{"status":"ok"}`)
	}))
	defer s.Close()
	got := probe(t.Context(), check{kind: kindReadiness, base: s.URL})
	if got.ok || got.status != 200 || got.reason != reasonBodyRead {
		t.Errorf("got %+v", got)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

type timeoutError struct{ error }

func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestTransportFailures(t *testing.T) {
	broken := errors.New("broken")
	respond := func(err error) roundTrip {
		return func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(failingReader{err}), Request: r}, nil
		}
	}
	refuse := func(err error) roundTrip {
		return func(*http.Request) (*http.Response, error) { return nil, err }
	}
	for _, tc := range []struct {
		name      string
		transport roundTrip
		status    int
		want      reason
	}{
		{"connection", refuse(broken), 0, reasonTransport},
		{"network timeout", refuse(timeoutError{broken}), 0, reasonTimeout},
		{"body", respond(broken), 200, reasonBodyRead},
		{"body timeout", respond(timeoutError{broken}), 200, reasonTimeout},
	} {
		got := probeWith(t.Context(), tc.transport, check{kind: kindReadiness, base: "http://api"})
		if got.ok || got.status != tc.status || got.reason != tc.want {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestInvalidRequests(t *testing.T) {
	calls := 0
	transport := roundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("unexpected request")
	})
	for _, c := range []check{{kind: "", base: "http://api"}, {kind: "Scrape", base: "http://api"}, {kind: kindReadiness, base: "http://api\n"}} {
		if got := probeWith(t.Context(), transport, c); got != (result{reason: reasonRequest}) {
			t.Errorf("%q: %+v", c.kind, got)
		}
	}
	if calls != 0 {
		t.Errorf("sent %d requests", calls)
	}
}

func TestPlaywrightKeepsCountsWhenUnhealthy(t *testing.T) {
	got := decodePlaywright([]byte(`{"status":"down","activePages":1,"maxConcurrentPages":2}`), result{status: 200})
	if want := (result{status: 200, active: 1, capacity: 2, reason: reasonUnhealthy}); got != want {
		t.Errorf("got %+v", got)
	}
}

func TestReasonsAreLogSafe(t *testing.T) {
	for _, r := range []reason{reasonRequest, reasonTimeout, reasonTransport, reasonHTTPStatus, reasonBodyRead, reasonBodySize, reasonJSON, reasonUnhealthy, reasonUpstream, reasonTarget, reasonEmpty, reasonMarker, reasonNoResults} {
		if r == "" || strings.Trim(string(r), "abcdefghijklmnopqrstuvwxyz_") != "" {
			t.Errorf("reason %q needs quoting", r)
		}
	}
}
