package observability

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"time"
)

type contextKey int

const correlationKey contextKey = iota

// NewCorrelationID returns a fresh opaque correlation identifier.
func NewCorrelationID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	if prefix != "" {
		return prefix + "-" + id
	}
	return id
}

func WithCorrelationID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, correlationKey, id)
}

func CorrelationID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(correlationKey).(string); ok {
		return v
	}
	return ""
}

// WorkerContext ensures a background cycle/job context carries a correlation
// ID. If the incoming context already has one (for example a request-driven
// job), it is preserved.
func WorkerContext(ctx context.Context, worker string) (context.Context, string) {
	if id := CorrelationID(ctx); id != "" {
		return ctx, id
	}
	id := NewCorrelationID(worker)
	return WithCorrelationID(ctx, id), id
}

// WorkerLogger returns a structured logger carrying worker and correlation ID.
func WorkerLogger(ctx context.Context, worker string) *slog.Logger {
	_, id := WorkerContext(ctx, worker)
	return slog.Default().With("worker", worker, "correlation_id", id)
}

// RecordWorkerRun records worker liveness/result metrics on the default
// registry. worker should be a bounded static name.
func RecordWorkerRun(worker string, err error) {
	status := "ok"
	if err != nil {
		status = "error"
	}
	IncCounter("sewio_worker_runs_total", map[string]string{"worker": worker, "status": status}, 1)
	if err == nil {
		SetGauge("sewio_worker_last_success_timestamp_seconds", map[string]string{"worker": worker}, float64(time.Now().Unix()))
	}
}
