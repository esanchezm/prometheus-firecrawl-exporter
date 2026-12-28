package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfg, err := parseConfig(os.Args[1:], os.LookupEnv)
	if err == flag.ErrHelp {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	m := newMetrics()
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.handler)
	mux.HandleFunc("GET /-/healthy", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := http.Server{Addr: cfg.listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() {
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	for _, c := range cfg.checks() {
		go m.loop(ctx, c, cfg.interval, cfg.timeout)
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
