package main

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type sample struct {
	result
	duration       time.Duration
	finished       time.Time
	runs, failures uint64
}
type metrics struct {
	mu      sync.RWMutex
	latest  map[string]sample
	enabled []string // Fixed before the workers start.
	handler http.Handler
	log     *log.Logger
}

func newMetrics(checks ...check) *metrics {
	m := &metrics{latest: make(map[string]sample), log: log.Default()}
	for _, c := range checks {
		m.enabled = append(m.enabled, c.kind)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(m)
	m.handler = promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	return m
}
func (m *metrics) record(kind string, r result, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.latest[kind]
	s.result = r
	s.duration = d
	s.finished = time.Now()
	s.runs++
	if !r.ok {
		s.failures++
	}
	m.latest[kind] = s
}
func desc(name, help string) *prometheus.Desc {
	return prometheus.NewDesc("firecrawl_probe_"+name, help, []string{"probe"}, nil)
}

var (
	enabled  = desc("enabled", "Always 1 for each configured probe, even before its first result.")
	success  = desc("success", "Whether the last completed probe passed.")
	duration = desc("duration_seconds", "Elapsed time of the last probe in seconds.")
	status   = desc("http_status_code", "Endpoint HTTP response code, or zero without a response.")
	finished = desc("timestamp_seconds", "Unix timestamp of the last completed probe.")
	runs     = desc("runs_total", "Total completed probes.")
	failures = desc("failures_total", "Total failed probes.")
	active   = prometheus.NewDesc("firecrawl_playwright_active_pages", "Current active browser pages.", nil, nil)
	capacity = prometheus.NewDesc("firecrawl_playwright_max_pages", "Configured concurrent browser page limit.", nil, nil)
)

func (m *metrics) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{enabled, success, duration, status, finished, runs, failures, active, capacity} {
		ch <- d
	}
}
func (m *metrics) Collect(ch chan<- prometheus.Metric) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, k := range m.enabled {
		ch <- prometheus.MustNewConstMetric(enabled, prometheus.GaugeValue, 1, k)
	}
	for k, s := range m.latest {
		pass := 0.
		if s.ok {
			pass = 1
		}
		for d, v := range map[*prometheus.Desc]float64{success: pass, duration: s.duration.Seconds(), status: float64(s.status), finished: float64(s.finished.Unix())} {
			ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, k)
		}
		ch <- prometheus.MustNewConstMetric(runs, prometheus.CounterValue, float64(s.runs), k)
		ch <- prometheus.MustNewConstMetric(failures, prometheus.CounterValue, float64(s.failures), k)
		if k == kindPlaywright && s.capacity > 0 {
			ch <- prometheus.MustNewConstMetric(active, prometheus.GaugeValue, float64(s.active))
			ch <- prometheus.MustNewConstMetric(capacity, prometheus.GaugeValue, float64(s.capacity))
		}
	}
}
