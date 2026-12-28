package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type check struct{ kind, base, key, target, marker string }
type result struct {
	ok                       bool
	status, active, capacity int
}

var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func probe(ctx context.Context, c check) result {
	var out result
	path, method := "/v2/scrape", "POST"
	payload := map[string]any{"url": c.target, "formats": []string{"markdown"}, "maxAge": 0, "onlyMainContent": false}
	switch c.kind {
	case "readiness":
		path, method, payload = "/v0/health/readiness", "GET", nil
	case "playwright":
		path, method, payload = "/health", "GET", nil
	case "search":
		path = "/v2/search"
		payload = map[string]any{"query": c.target, "limit": 1, "sources": []string{"web"}}
	case "javascript":
		payload["waitFor"] = 1000
	}
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			return out
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, &body)
	if err != nil {
		return out
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" && c.kind != "playwright" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	out.status = resp.StatusCode
	if out.status/100 != 2 {
		return out
	}
	const limit = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return out
	}
	switch c.kind {
	case "readiness", "playwright":
		var h struct {
			Status                          string
			ActivePages, MaxConcurrentPages *int
		}
		if json.Unmarshal(raw, &h) != nil {
			return out
		}
		if c.kind == "readiness" {
			out.ok = h.Status == "ok"
			return out
		}
		if h.ActivePages != nil && h.MaxConcurrentPages != nil && *h.ActivePages >= 0 && *h.MaxConcurrentPages > 0 {
			out.active, out.capacity = *h.ActivePages, *h.MaxConcurrentPages
			out.ok = h.Status == "healthy"
		}
		return out
	case "search":
		var s struct {
			Success bool
			Data    struct{ Web []struct{ URL string } }
		}
		out.ok = json.Unmarshal(raw, &s) == nil && s.Success && len(s.Data.Web) > 0 && strings.TrimSpace(s.Data.Web[0].URL) != ""
		return out
	}
	var v struct {
		Success bool
		Data    struct {
			Markdown string
			Metadata struct{ StatusCode int }
		}
	}
	if json.Unmarshal(raw, &v) != nil || !v.Success {
		return out
	}
	text := strings.TrimSpace(v.Data.Markdown)
	out.ok = v.Data.Metadata.StatusCode < 400 && text != "" && strings.Contains(text, c.marker)
	return out
}
