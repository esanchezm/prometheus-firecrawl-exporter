package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
)

const (
	kindReadiness  = "readiness"
	kindScrape     = "scrape"
	kindJavaScript = "javascript"
	kindSearch     = "search"
	kindPlaywright = "playwright"
)

// reason is logged, so it must stay a fixed string without upstream or configured text.
type reason string

const (
	reasonRequest     reason = "invalid_request"
	reasonTimeout     reason = "timeout"
	reasonTransport   reason = "connection_error"
	reasonHTTPStatus  reason = "http_status"
	reasonBodyRead    reason = "body_read_error"
	reasonBodySize    reason = "body_too_large"
	reasonJSON        reason = "invalid_json"
	reasonUnhealthy   reason = "unhealthy"
	reasonUpstream    reason = "upstream_error"
	reasonTarget      reason = "target_status"
	reasonEmpty       reason = "empty_content"
	reasonMarker      reason = "marker_mismatch"
	reasonNoResults   reason = "no_results"
	maxResponseLength        = 4 << 20
)

type check struct{ kind, base, key, target, marker string }

// result has a reason exactly when ok is false.
type result struct {
	ok                       bool
	reason                   reason
	status, active, capacity int
}

// fail keeps what is already known, such as the endpoint status.
func (r result) fail(why reason) result {
	r.ok, r.reason = false, why
	return r
}

func (r result) pass() result {
	r.ok, r.reason = true, ""
	return r
}

func probe(ctx context.Context, c check) result { return probeWith(ctx, http.DefaultTransport, c) }

// probeWith sends a single request. It bypasses http.Client, which parses the Location
// header even when redirects are off and drops the response if that fails.
func probeWith(ctx context.Context, transport http.RoundTripper, c check) result {
	var out result
	req, err := newRequest(ctx, c)
	if err != nil {
		return out.fail(reasonRequest)
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return out.fail(ioReason(ctx, err, reasonTransport))
	}
	defer resp.Body.Close()
	out.status = resp.StatusCode
	if out.status/100 != 2 {
		return out.fail(reasonHTTPStatus)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseLength+1))
	if err != nil {
		return out.fail(ioReason(ctx, err, reasonBodyRead))
	}
	if len(raw) > maxResponseLength {
		return out.fail(reasonBodySize)
	}
	switch c.kind {
	case kindReadiness:
		return decodeReadiness(raw, out)
	case kindPlaywright:
		return decodePlaywright(raw, out)
	case kindSearch:
		return decodeSearch(raw, out)
	default: // newRequest rejected everything but the two extraction kinds.
		return decodeExtraction(raw, c.marker, out)
	}
}

// ioReason also asks the error, because a network deadline can expire just before the context.
func ioReason(ctx context.Context, err error, other reason) reason {
	var timeout net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return reasonTimeout
	}
	return other
}

func newRequest(ctx context.Context, c check) (*http.Request, error) {
	var path string
	var payload map[string]any
	switch c.kind {
	case kindReadiness:
		path = "/v0/health/readiness"
	case kindPlaywright:
		path = "/health"
	case kindScrape, kindJavaScript:
		path = "/v2/scrape"
		payload = map[string]any{"url": c.target, "formats": []string{"markdown"}, "maxAge": 0, "onlyMainContent": false}
		if c.kind == kindJavaScript {
			payload["waitFor"] = 1000
		}
	case kindSearch:
		path = "/v2/search"
		payload = map[string]any{"query": c.target, "limit": 1, "sources": []string{"web"}}
	default:
		return nil, errors.New("unknown probe kind")
	}
	method, body := http.MethodGet, []byte(nil)
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return nil, err
		}
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" && c.kind != kindPlaywright {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	return req, nil
}

func decodeReadiness(raw []byte, out result) result {
	var v struct{ Status string }
	if json.Unmarshal(raw, &v) != nil {
		return out.fail(reasonJSON)
	}
	if v.Status != "ok" {
		return out.fail(reasonUnhealthy)
	}
	return out.pass()
}

func decodePlaywright(raw []byte, out result) result {
	var v struct {
		Status                          string
		ActivePages, MaxConcurrentPages *int
	}
	if json.Unmarshal(raw, &v) != nil {
		return out.fail(reasonJSON)
	}
	if v.ActivePages == nil || v.MaxConcurrentPages == nil || *v.ActivePages < 0 || *v.MaxConcurrentPages <= 0 {
		return out.fail(reasonUnhealthy)
	}
	out.active, out.capacity = *v.ActivePages, *v.MaxConcurrentPages
	if v.Status != "healthy" {
		return out.fail(reasonUnhealthy)
	}
	return out.pass()
}

func decodeSearch(raw []byte, out result) result {
	var v struct {
		Success bool
		Data    struct{ Web []struct{ URL string } }
	}
	if json.Unmarshal(raw, &v) != nil {
		return out.fail(reasonJSON)
	}
	if !v.Success {
		return out.fail(reasonUpstream)
	}
	if len(v.Data.Web) == 0 || strings.TrimSpace(v.Data.Web[0].URL) == "" {
		return out.fail(reasonNoResults)
	}
	return out.pass()
}

func decodeExtraction(raw []byte, marker string, out result) result {
	var v struct {
		Success bool
		Data    struct {
			Markdown string
			Metadata struct{ StatusCode *int }
		}
	}
	if json.Unmarshal(raw, &v) != nil {
		return out.fail(reasonJSON)
	}
	if !v.Success {
		return out.fail(reasonUpstream)
	}
	// Some deployments omit the page status. Only a reported value can fail the probe.
	if code := v.Data.Metadata.StatusCode; code != nil && (*code < 200 || *code >= 400) {
		return out.fail(reasonTarget)
	}
	text := strings.TrimSpace(v.Data.Markdown)
	if text == "" {
		return out.fail(reasonEmpty)
	}
	if !strings.Contains(text, marker) {
		return out.fail(reasonMarker)
	}
	return out.pass()
}
