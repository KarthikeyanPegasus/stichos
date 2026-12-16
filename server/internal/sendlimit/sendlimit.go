// Package sendlimit provides the shared database-backed email sending limit
// used by all background email workers (customer queue, staff deliveries,
// buyer transactional email, CRM campaigns/reminders/internal notifications).
package sendlimit

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const DefaultRateLimitPerMinute = 60

// Policy mirrors notification_global_settings.key='delivery'.
type Policy struct {
	RateLimitPerMinute int `json:"rate_limit_per_minute"`
	MaxAttempts        int `json:"max_attempts"`
	BackoffSeconds     int `json:"backoff_seconds"`
	MaxBackoffSeconds  int `json:"max_backoff_seconds"`
}

func Normalize(p Policy) Policy {
	if p.RateLimitPerMinute <= 0 {
		p.RateLimitPerMinute = DefaultRateLimitPerMinute
	}
	if p.MaxAttempts <= 0 || p.MaxAttempts > 20 {
		p.MaxAttempts = 5
	}
	if p.BackoffSeconds <= 0 {
		p.BackoffSeconds = 60
	}
	if p.MaxBackoffSeconds <= 0 {
		p.MaxBackoffSeconds = 1800
	}
	return p
}

// LoadPolicy reads the global delivery policy; missing/invalid values fall back
// to safe defaults.
func LoadPolicy(ctx context.Context, pool *pgxpool.Pool) Policy {
	p := Policy{RateLimitPerMinute: DefaultRateLimitPerMinute, MaxAttempts: 5,
		BackoffSeconds: 60, MaxBackoffSeconds: 1800}
	if pool == nil {
		return p
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='delivery'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &p)
	}
	return Normalize(p)
}

// Backoff returns the retry delay after the given attempt count (1-based).
func Backoff(p Policy, attempt int) time.Duration {
	p = Normalize(p)
	seconds := p.BackoffSeconds
	for i := 1; i < attempt; i++ {
		seconds *= 2
		if seconds >= p.MaxBackoffSeconds {
			seconds = p.MaxBackoffSeconds
			break
		}
	}
	if seconds <= 0 {
		seconds = p.BackoffSeconds
	}
	if seconds > p.MaxBackoffSeconds {
		seconds = p.MaxBackoffSeconds
	}
	return time.Duration(seconds) * time.Second
}

// Acquire atomically reserves one send slot in the current minute window.
// It returns (false, nil) when the configured limit has been reached.
func Acquire(ctx context.Context, pool *pgxpool.Pool, limit int) (bool, error) {
	if pool == nil || limit <= 0 {
		return true, nil
	}
	var count int
	err := pool.QueryRow(ctx, `
		INSERT INTO notification_send_windows (window_start, sent_count, updated_at)
		VALUES (date_trunc('minute', now()), 1, now())
		ON CONFLICT (window_start) DO UPDATE
		SET sent_count = notification_send_windows.sent_count + 1,
		    updated_at = now()
		WHERE notification_send_windows.sent_count < $1
		RETURNING sent_count`, limit).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// NextWindow returns the next minute boundary (for rescheduling rate-limited jobs).
func NextWindow(now time.Time) time.Time {
	return now.UTC().Truncate(time.Minute).Add(time.Minute)
}
