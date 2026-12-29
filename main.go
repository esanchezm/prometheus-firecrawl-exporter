package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func main() {
	cfg, err := parseConfig(os.Args[1:], os.LookupEnv)
	if err == flag.ErrHelp {
		return
	}
	if err == errVersion {
		printVersion(os.Stdout)
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}

// shutdownTimeout covers both HTTP connections and probe workers.
var shutdownTimeout = 5 * time.Second

// run binds the listener before any probe can generate upstream traffic.
func run(ctx context.Context, cfg config) error {
	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return settingError("listen", listenProblem(err))
	}
	return serve(ctx, cfg, ln)
}

// listenProblem leaves out the address, which network errors normally include.
func listenProblem(err error) string {
	var sys *os.SyscallError
	var addr *net.AddrError
	var dns *net.DNSError
	switch {
	case errors.As(err, &sys):
		return "cannot be used: " + sys.Error()
	case errors.As(err, &addr):
		return "cannot be used: " + addr.Err
	case errors.As(err, &dns):
		return "cannot be used: " + dns.Err
	}
	return "cannot be used"
}

func serve(ctx context.Context, cfg config, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	checks := cfg.checks()
	m := newMetrics(checks...)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.handler)
	mux.HandleFunc("GET /-/healthy", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	var workers sync.WaitGroup
	for _, c := range checks {
		workers.Go(func() { m.loop(ctx, c, cfg.interval, cfg.timeout) })
	}

	var err error
	select {
	case <-ctx.Done():
	case err = <-served:
	}
	cancel()
	stopped := make(chan struct{})
	go func() {
		workers.Wait()
		close(stopped)
	}()
	shutdown, release := context.WithTimeout(context.Background(), shutdownTimeout)
	defer release()
	if e := srv.Shutdown(shutdown); e != nil {
		log.Printf("forcing open connections closed: %v", e)
		srv.Close()
	}
	select {
	case <-stopped:
		return err
	case <-shutdown.Done():
	}
	// Both channels may be ready when connections used up the whole budget.
	select {
	case <-stopped:
		return err
	default:
		return errors.Join(err, errors.New("probe workers did not stop in time"))
	}
}

func (m *metrics) loop(ctx context.Context, c check, interval, timeout time.Duration) {
	for ctx.Err() == nil {
		start := time.Now()
		req, cancel := context.WithTimeout(ctx, timeout)
		r := probe(req, c)
		cancel()
		if ctx.Err() != nil {
			return // Shutdown interrupted the attempt, so it says nothing about the upstream.
		}
		elapsed := time.Since(start)
		m.record(c.kind, r, elapsed)
		if !r.ok {
			m.log.Printf("probe=%s failed http_status=%d reason=%s duration=%.3fs", c.kind, r.status, r.reason, elapsed.Seconds())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
