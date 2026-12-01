package observability

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

type key struct {
	method string
	path   string
	status string
}

type series struct {
	count   uint64
	sum     float64
	buckets []uint64
}

// Metrics is a small dependency-free Prometheus text exposition registry.
type Metrics struct {
	mu       sync.Mutex
	requests map[key]*series
}

func NewMetrics() *Metrics {
	return &Metrics{requests: map[key]*series{}}
}

func (m *Metrics) Observe(method, path string, status int, duration time.Duration) {
	if path == "" {
		path = "unknown"
	}
	k := key{method: method, path: path, status: fmt.Sprintf("%d", status)}
	seconds := duration.Seconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.requests[k]
	if !ok {
		s = &series{buckets: make([]uint64, len(buckets))}
		m.requests[k] = s
	}
	s.count++
	s.sum += seconds
	for i, b := range buckets {
		if seconds <= b {
			s.buckets[i]++
		}
	}
}

func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	m.mu.Lock()
	keys := make([]key, 0, len(m.requests))
	for k := range m.requests {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.path != b.path {
			return a.path < b.path
		}
		if a.method != b.method {
			return a.method < b.method
		}
		return a.status < b.status
	})
	fmt.Fprintln(w, "# HELP sewio_http_requests_total Total HTTP requests.")
	fmt.Fprintln(w, "# TYPE sewio_http_requests_total counter")
	for _, k := range keys {
		fmt.Fprintf(w, "sewio_http_requests_total{method=%q,path=%q,status=%q} %d\n",
			escape(k.method), escape(k.path), escape(k.status), m.requests[k].count)
	}
	fmt.Fprintln(w, "# HELP sewio_http_request_duration_seconds HTTP request duration.")
	fmt.Fprintln(w, "# TYPE sewio_http_request_duration_seconds histogram")
	for _, k := range keys {
		s := m.requests[k]
		label := fmt.Sprintf("method=%q,path=%q,status=%q", escape(k.method), escape(k.path), escape(k.status))
		for i, b := range buckets {
			fmt.Fprintf(w, "sewio_http_request_duration_seconds_bucket{%s,le=%q} %d\n", label, trimFloat(b), s.buckets[i])
		}
		fmt.Fprintf(w, "sewio_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n", label, s.count)
		fmt.Fprintf(w, "sewio_http_request_duration_seconds_sum{%s} %f\n", label, s.sum)
		fmt.Fprintf(w, "sewio_http_request_duration_seconds_count{%s} %d\n", label, s.count)
	}
	m.mu.Unlock()
}

func escape(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n").Replace(s)
}

func trimFloat(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
}
