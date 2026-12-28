package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:9716", "HTTP listen address")
	api := flag.String("api", "http://127.0.0.1:3002", "Firecrawl base URL")
	target := flag.String("scrape-url", "", "URL to extract without cache")
	marker := flag.String("expect", "", "Required substring in extracted Markdown")
	js := flag.String("js-url", "", "URL with a JavaScript-generated marker")
	jsMarker := flag.String("js-expect", "", "Required rendered substring")
	query := flag.String("search", "", "Web search query")
	pw := flag.String("playwright", "", "Playwright service base URL")
	interval := flag.Duration("interval", 5*time.Minute, "Delay between runs of each probe")
	timeout := flag.Duration("timeout", 30*time.Second, "Deadline per request")
	flag.Parse()
	if *interval <= 0 || *timeout <= 0 || flag.NArg() != 0 {
		log.Fatal("expected positive durations and no positional arguments")
	}
	if (*js == "") != (*jsMarker == "") || (*marker != "" && *target == "") {
		log.Fatal("pair -js-url with -js-expect and use -expect only with -scrape-url")
	}
	for _, addr := range []string{*api, *pw, *target, *js} {
		if addr == "" {
			continue
		}
		u, err := url.Parse(addr)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			log.Fatal("expected HTTP(S) URLs without credentials")
		}
	}
	if *api == "" {
		log.Fatal("missing API URL")
	}
	base := strings.TrimRight(*api, "/")
	key := os.Getenv("FIRECRAWL_API_KEY")
	checks := []check{{kind: "readiness", base: base, key: key}}
	if *target != "" {
		checks = append(checks, check{"scrape", base, key, *target, *marker})
	}
	if *js != "" {
		checks = append(checks, check{"javascript", base, key, *js, *jsMarker})
	}
	if *query != "" {
		checks = append(checks, check{"search", base, key, *query, ""})
	}
	if *pw != "" {
		checks = append(checks, check{kind: "playwright", base: strings.TrimRight(*pw, "/")})
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	m := newMetrics()
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.handler)
	mux.HandleFunc("GET /-/healthy", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() {
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	for _, c := range checks {
		go m.loop(ctx, c, *interval, *timeout)
	}
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Print(err)
	}
}

func (m *metrics) loop(ctx context.Context, c check, interval, timeout time.Duration) {
	for ctx.Err() == nil {
		start := time.Now()
		req, cancel := context.WithTimeout(ctx, timeout)
		r := probe(req, c)
		cancel()
		m.record(c.kind, r, time.Since(start))
		if !r.ok && ctx.Err() == nil {
			log.Printf("probe=%s failed http_status=%d", c.kind, r.status)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
