// Package metrics exposes Kugada operational and Gateway API diagnostic metrics for Prometheus.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Collector owns Kugada's Prometheus registry and operational + diagnostic metrics.
type Collector struct {
	registry         *prometheus.Registry
	httpRequests     *prometheus.CounterVec
	httpDuration     *prometheus.HistogramVec
	cacheSynced      prometheus.Gauge
	sseClients       prometheus.Gauge
	diagnosticIssues *prometheus.GaugeVec
}

// New creates an isolated Prometheus Collector with Go/process runtime collectors.
func New() *Collector {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	c := &Collector{
		registry: reg,
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kugada_http_requests_total",
			Help: "Total HTTP requests served by Kugada.",
		}, []string{"method", "route", "status"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "kugada_http_request_duration_seconds",
			Help:    "HTTP request latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		cacheSynced: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "kugada_cache_synced",
			Help: "1 if Kubernetes Informer caches have completed initial sync, 0 otherwise.",
		}),
		sseClients: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "kugada_sse_clients",
			Help: "Current number of active SSE client connections.",
		}),
		diagnosticIssues: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "kugada_diagnostic_issues",
			Help: "Current count of detected Gateway API diagnostic issues.",
		}, []string{"code", "severity", "namespace"}),
	}

	reg.MustRegister(
		c.httpRequests,
		c.httpDuration,
		c.cacheSynced,
		c.sseClients,
		c.diagnosticIssues,
	)

	return c
}

// Handler returns the HTTP handler for the dedicated /metrics endpoint.
func (c *Collector) Handler() http.Handler {
	return promhttp.HandlerFor(c.registry, promhttp.HandlerOpts{})
}

// ObserveHTTP records request count and duration.
func (c *Collector) ObserveHTTP(method, route string, status int, d time.Duration) {
	c.httpRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	c.httpDuration.WithLabelValues(method, route).Observe(d.Seconds())
}

// SetCacheSynced updates the informer cache sync gauge.
func (c *Collector) SetCacheSynced(synced bool) {
	if synced {
		c.cacheSynced.Set(1)
	} else {
		c.cacheSynced.Set(0)
	}
}

// SetSSEClients updates the connected SSE client gauge.
func (c *Collector) SetSSEClients(n int) {
	c.sseClients.Set(float64(n))
}

// IssueKey uniquely identifies a diagnostic metric bucket.
type IssueKey struct {
	Code      string
	Severity  string
	Namespace string
}

// ReplaceDiagnosticIssues atomically resets and replaces diagnostic issue counts.
func (c *Collector) ReplaceDiagnosticIssues(counts map[IssueKey]int) {
	c.diagnosticIssues.Reset()
	for k, v := range counts {
		c.diagnosticIssues.WithLabelValues(k.Code, k.Severity, k.Namespace).Set(float64(v))
	}
}
