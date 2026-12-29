package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const testDeadline = 10 * time.Second

func await[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(testDeadline):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// blockingStub reports each request, then holds it until the client gives up.
func blockingStub(t *testing.T) (url string, started, canceled chan struct{}) {
	t.Helper()
	started, canceled = make(chan struct{}, 10), make(chan struct{}, 10)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	t.Cleanup(s.Close)
	return s.URL, started, canceled
}

func startLoop(t *testing.T, m *metrics, base string, interval, timeout time.Duration) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.loop(ctx, check{kind: "readiness", base: base}, interval, timeout)
	}()
	return cancel, done
}

func (m *metrics) snapshot(kind string) sample {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.latest[kind]
}

func awaitRuns(t *testing.T, m *metrics, want uint64) sample {
	t.Helper()
	for end := time.Now().Add(testDeadline); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if s := m.snapshot("readiness"); s.runs >= want {
			return s
		}
	}
	t.Fatalf("never recorded %d runs", want)
	return sample{}
}

func TestProbeLoopReruns(t *testing.T) {
	var calls atomic.Int32
	second := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v0/health/readiness" {
			t.Error("followed redirect")
		}
		if calls.Add(1) == 1 {
			http.Redirect(w, r, "/unexpected", http.StatusFound)
			return
		}
		close(second)
		<-r.Context().Done()
	}))
	defer s.Close()
	m := newMetrics()
	cancel, done := startLoop(t, m, s.URL, time.Millisecond, testDeadline)
	await(t, second, "second attempt")
	before := m.snapshot("readiness")
	if before.runs != 1 || before.failures != 1 || before.status != http.StatusFound {
		t.Fatalf("after redirect: %+v", before)
	}
	cancel()
	await(t, done, "loop exit")
	if after := m.snapshot("readiness"); after != before {
		t.Fatalf("cancellation changed snapshot: %+v, was %+v", after, before)
	}
}

func TestProbeLoopDeadline(t *testing.T) {
	url, _, canceled := blockingStub(t)
	m := newMetrics()
	cancel, done := startLoop(t, m, url, time.Hour, 20*time.Millisecond)
	if s := awaitRuns(t, m, 1); s.runs != 1 || s.failures != 1 || s.ok || s.status != 0 {
		t.Fatalf("after timeout: %+v", s)
	}
	await(t, canceled, "upstream cancellation")
	cancel()
	await(t, done, "loop exit")
}

func TestProbeLoopCancelInFlight(t *testing.T) {
	url, started, canceled := blockingStub(t)
	m := newMetrics()
	cancel, done := startLoop(t, m, url, time.Hour, time.Hour)
	await(t, started, "request")
	cancel()
	await(t, canceled, "upstream cancellation")
	await(t, done, "loop exit")
	if s := m.snapshot("readiness"); s != (sample{}) {
		t.Fatalf("recorded interrupted attempt: %+v", s)
	}
}

func TestProbeLoopCancelDuringInterval(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"status":"ok"}`)
	}))
	defer s.Close()
	m := newMetrics()
	cancel, done := startLoop(t, m, s.URL, time.Hour, testDeadline)
	before := awaitRuns(t, m, 1)
	cancel()
	await(t, done, "loop exit")
	if after := m.snapshot("readiness"); after != before || !after.ok || after.failures != 0 || calls.Load() != 1 {
		t.Fatalf("snapshot %+v, was %+v, calls %d", after, before, calls.Load())
	}
}

func testConfig(api string) config {
	return config{listen: "127.0.0.1:0", api: api, interval: time.Hour, timeout: time.Hour}
}

func startServe(t *testing.T, cfg config) (net.Listener, context.CancelFunc, <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, ln) }()
	return ln, cancel, done
}

func TestRunBindFailureSendsNoProbes(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer s.Close()
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	for _, addr := range []string{held.Addr().String(), "127.0.0.1:99999", "no-port"} {
		cfg := testConfig(s.URL)
		cfg.listen = addr
		if err := run(t.Context(), cfg); err == nil {
			t.Errorf("%s: no error", addr)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("sent %d requests", n)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	url, started, canceled := blockingStub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, testConfig(url)) }()
	await(t, started, "request")
	cancel()
	await(t, canceled, "upstream cancellation")
	if err := await(t, done, "run exit"); err != nil {
		t.Fatal(err)
	}
}

func TestRunRoutes(t *testing.T) {
	url, _, _ := blockingStub(t)
	ln, cancel, done := startServe(t, testConfig(url))
	hc := &http.Client{Timeout: testDeadline}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/-/healthy", 200},
		{"GET", "/metrics", 200},
		{"POST", "/metrics", 405},
		{"POST", "/-/healthy", 405},
		{"GET", "/unknown", 404},
	} {
		req, err := http.NewRequest(tc.method, "http://"+ln.Addr().String()+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Errorf("%s %s: got %d", tc.method, tc.path, resp.StatusCode)
		}
	}
	hc.CloseIdleConnections()
	cancel()
	if err := await(t, done, "serve exit"); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownOnServeError(t *testing.T) {
	url, started, canceled := blockingStub(t)
	cfg := testConfig(url)
	cfg.pw = url
	ln, _, done := startServe(t, cfg)
	for range 2 {
		await(t, started, "request")
	}
	ln.Close()
	for range 2 {
		await(t, canceled, "upstream cancellation")
	}
	if err := await(t, done, "serve exit"); err == nil {
		t.Fatal("serve error was dropped")
	}
}

func TestShutdownForcesConnections(t *testing.T) {
	old := shutdownTimeout
	shutdownTimeout = 50 * time.Millisecond
	defer func() { shutdownTimeout = old }()
	url, started, _ := blockingStub(t)
	ln, cancel, done := startServe(t, testConfig(url))
	await(t, started, "request")
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "GET /metrics HTTP/1.1\r\n")
	cancel()
	if err := await(t, done, "serve exit"); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(testDeadline))
	if _, err := io.ReadAll(conn); os.IsTimeout(err) {
		t.Fatal("connection left open")
	}
}

// TestExporterProcess is the child process started by exporterCommand.
func TestExporterProcess(t *testing.T) {
	args, ok := os.LookupEnv("EXPORTER_TEST_ARGS")
	if !ok {
		t.Skip("only runs as a child process")
	}
	os.Args = append(os.Args[:1], strings.Fields(args)...)
	main()
}

// exporterCommand runs the real main function without the caller's environment,
// which may hold settings for a live deployment.
func exporterCommand(t *testing.T, args string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testDeadline)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestExporterProcess$")
	cmd.Env = []string{"EXPORTER_TEST_ARGS=" + args}
	return cmd
}

func TestShutdownSignal(t *testing.T) {
	t.Setenv("EXPORTER_INTERVAL", "invalid") // Stops the child if it inherits the environment.
	url, started, canceled := blockingStub(t)
	cmd := exporterCommand(t, "-listen=127.0.0.1:0 -api="+url)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	await(t, started, "request")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	await(t, canceled, "upstream cancellation")
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if err := await(t, done, "process exit"); err != nil {
		t.Fatal(err)
	}
}

func TestStartupErrorsHideValues(t *testing.T) {
	const secret = "sentinel-secret"
	for _, tc := range []struct{ args, want string }{
		{"-timeout=" + secret, "timeout ("},
		{"-interval=" + secret, "interval ("},
		{"-listen=" + secret, "listen ("},
		{"-listen=127.0.0.1:" + secret, "listen ("},
		{"-listen=[" + secret, "listen ("},
		{"-api=" + secret, "api ("},
		{"-api-key=" + secret, "-api-key"},
		{"-version=" + secret, "-version"},
		{"---api=" + secret, "bad flag syntax"},
		{"-config=" + configFile(t, "search: *"+secret), "unknown YAML alias"},
		{"-config=" + configFile(t, "timeout: "+secret), "timeout ("},
	} {
		out, err := exporterCommand(t, tc.args).CombinedOutput()
		if err == nil {
			t.Errorf("%s: accepted", tc.args)
		}
		if strings.Contains(string(out), secret) || !strings.Contains(string(out), tc.want) {
			t.Errorf("%s: %s", tc.args, out)
		}
	}
	out, err := exporterCommand(t, "-help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "-scrape-url") {
		t.Errorf("help: %v: %s", err, out)
	}
}

func TestVersionReadsNothingElse(t *testing.T) {
	want := "prometheus-firecrawl-exporter dev\nrevision: unknown\nplatform: " + runtime.GOOS + "/" + runtime.GOARCH + "\n"
	for _, args := range []string{"-version", "-version -config=/does/not/exist", "-interval=bad -listen=bad -version"} {
		out, err := exporterCommand(t, args).Output()
		if err != nil || !strings.HasPrefix(string(out), want) {
			t.Errorf("%s: %v: %s", args, err, out)
		}
	}
	if _, err := parseConfig([]string{"-config", configFile(t, "version: true")}, envLookup(nil)); err == nil {
		t.Error("accepted version in YAML")
	}
}

func TestProbeLoopLogsReason(t *testing.T) {
	const secret = "sentinel"
	var calls atomic.Int32
	third := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // The server only notices a disconnect after this.
		switch calls.Add(1) {
		case 1:
			io.WriteString(w, `{"success":true,"data":{"markdown":"sentinel-body"}}`)
		case 2:
			io.WriteString(w, `{"success":true,"data":{"markdown":"sentinel-marker"}}`)
		default:
			close(third)
			<-r.Context().Done()
		}
	}))
	defer s.Close()
	var logs bytes.Buffer
	c := check{kind: kindScrape, base: s.URL + "/sentinel-base", key: "sentinel-key", target: "https://sentinel-target/?q=sentinel-query", marker: "sentinel-marker"}
	m := newMetrics(c)
	m.log = log.New(&logs, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.loop(ctx, c, time.Millisecond, testDeadline)
	}()
	await(t, third, "third attempt")
	if got := m.snapshot(kindScrape); !got.ok || got.reason != "" || got.runs != 2 || got.failures != 1 {
		t.Errorf("after recovery: %+v", got)
	}
	cancel() // The interrupted third attempt must not be logged.
	await(t, done, "loop exit")
	if !regexp.MustCompile(`^probe=scrape failed http_status=200 reason=marker_mismatch duration=\d+\.\d{3}s\n$`).Match(logs.Bytes()) {
		t.Errorf("unexpected log: %q", logs.String())
	}
	if strings.Contains(logs.String(), secret) {
		t.Error("log contains configured or upstream text")
	}
}
