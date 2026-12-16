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

type metricID struct {
	name   string
	labels string
}

type metricValue struct {
	labels map[string]string
	value  float64
}

// Default is the process-wide metrics registry shared by the HTTP API and
// background workers so /metrics exposes both request and worker metrics.
var Default = NewMetrics()

// Metrics is a small dependency-free Prometheus text exposition registry.
type Metrics struct {
	mu       sync.Mutex
	requests map[key]*series
	counters map[metricID]*metricValue
	gauges   map[metricID]*metricValue
	helps    map[string]string
}

func NewMetrics() *Metrics {
	return &Metrics{
		requests: map[key]*series{},
		counters: map[metricID]*metricValue{},
		gauges:   map[metricID]*metricValue{},
		helps:    map[string]string{},
	}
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

func labelKey(labels map[string]string) (string, map[string]string) {
	if len(labels) == 0 {
		return "", nil
	}
	keys := make([]string, 0, len(labels))
	copyLabels := make(map[string]string, len(labels))
	for k, v := range labels {
		if k == "" {
			continue
		}
		keys = append(keys, k)
		copyLabels[k] = v
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%s=%q", escape(k), escape(copyLabels[k]))
	}
	return b.String(), copyLabels
}

func formatLabels(labels string) string {
	if labels == "" {
		return ""
	}
	return "{" + labels + "}"
}

// IncCounter increments a labelled counter in this registry.
func (m *Metrics) IncCounter(name string, labels map[string]string, delta float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	labelStr, copyLabels := labelKey(labels)
	id := metricID{name: name, labels: labelStr}
	v, ok := m.counters[id]
	if !ok {
		v = &metricValue{labels: copyLabels}
		m.counters[id] = v
	}
	v.value += delta
}

// SetGauge sets a labelled gauge in this registry.
func (m *Metrics) SetGauge(name string, labels map[string]string, value float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	labelStr, copyLabels := labelKey(labels)
	id := metricID{name: name, labels: labelStr}
	m.gauges[id] = &metricValue{labels: copyLabels, value: value}
}

// IncCounter increments a counter on the process-wide Default registry.
func IncCounter(name string, labels map[string]string, delta float64) {
	Default.IncCounter(name, labels, delta)
}

// SetGauge sets a gauge on the process-wide Default registry.
func SetGauge(name string, labels map[string]string, value float64) {
	Default.SetGauge(name, labels, value)
}

func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	m.mu.Lock()
	defer m.mu.Unlock()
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
	writeMetricFamily(w, m.counters, "counter")
	writeMetricFamily(w, m.gauges, "gauge")
}

func writeMetricFamily(w http.ResponseWriter, values map[metricID]*metricValue, kind string) {
	byName := map[string][]metricID{}
	for id := range values {
		byName[id.name] = append(byName[id.name], id)
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		ids := byName[name]
		sort.Slice(ids, func(i, j int) bool { return ids[i].labels < ids[j].labels })
		fmt.Fprintf(w, "# TYPE %s %s\n", name, kind)
		for _, id := range ids {
			fmt.Fprintf(w, "%s%s %s\n", name, formatLabels(id.labels), formatMetricValue(values[id].value))
		}
	}
}

func formatMetricValue(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%g", v)
}

func escape(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n").Replace(s)
}

func trimFloat(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
}
