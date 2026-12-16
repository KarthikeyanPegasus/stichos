package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
	"github.com/shopspring/decimal"
)

type MachineTelemetryWorker struct {
	pool     *pgxpool.Pool
	interval time.Duration
}

func NewMachineTelemetryWorker(pool *pgxpool.Pool) *MachineTelemetryWorker {
	return &MachineTelemetryWorker{pool: pool, interval: 15 * time.Minute}
}

func (w *MachineTelemetryWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "machine_telemetry")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("machine_telemetry", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "machine telemetry worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *MachineTelemetryWorker) ProcessOnce(ctx context.Context) error {
	if _, err := w.pool.Exec(ctx, `
		INSERT INTO machine_telemetry_daily
			(tenant_id, machine_id, day, readings, running_readings, idle_readings,
			 breakdown_readings, avg_value, min_value, max_value, last_value, last_unit)
		SELECT tenant_id, machine_id, recorded_at::date,
		       count(*),
		       count(*) FILTER (WHERE lower(COALESCE(status,'')) IN ('running','in_use')),
		       count(*) FILTER (WHERE lower(COALESCE(status,'')) = 'idle'),
		       count(*) FILTER (WHERE lower(COALESCE(status,'')) = 'breakdown'),
		       avg(value), min(value), max(value),
		       (array_agg(value ORDER BY recorded_at DESC))[1],
		       (array_agg(unit ORDER BY recorded_at DESC))[1]
		FROM hardware_readings
		WHERE machine_id IS NOT NULL AND recorded_at >= CURRENT_DATE - 7
		GROUP BY tenant_id, machine_id, recorded_at::date
		ON CONFLICT (tenant_id, machine_id, day) DO UPDATE SET
		  readings=EXCLUDED.readings, running_readings=EXCLUDED.running_readings,
		  idle_readings=EXCLUDED.idle_readings, breakdown_readings=EXCLUDED.breakdown_readings,
		  avg_value=EXCLUDED.avg_value, min_value=EXCLUDED.min_value, max_value=EXCLUDED.max_value,
		  last_value=EXCLUDED.last_value, last_unit=EXCLUDED.last_unit, updated_at=now()`); err != nil {
		return err
	}

	rows, err := w.pool.Query(ctx, `
		SELECT m.tenant_id, m.id, m.name, r.min_value::text, r.max_value::text,
		       r.idle_after_minutes, lr.value::text, lr.recorded_at, COALESCE(lr.status,'')
		FROM machine_telemetry_rules r
		JOIN machines m ON m.tenant_id=r.tenant_id AND m.id=r.machine_id
		LEFT JOIN LATERAL (
		  SELECT value, recorded_at, status FROM hardware_readings hr
		  WHERE hr.tenant_id=m.tenant_id AND hr.machine_id=m.id
		  ORDER BY hr.recorded_at DESC LIMIT 1
		) lr ON TRUE
		WHERE r.enabled`)
	if err != nil {
		return err
	}
	type machine struct {
		tenantID, id, name string
		minValue, maxValue *string
		idleAfter          int
		latestValue        *string
		lastReadingAt      *time.Time
		latestStatus       string
	}
	var machines []machine
	for rows.Next() {
		var item machine
		if err := rows.Scan(&item.tenantID, &item.id, &item.name, &item.minValue, &item.maxValue,
			&item.idleAfter, &item.latestValue, &item.lastReadingAt, &item.latestStatus); err != nil {
			rows.Close()
			return err
		}
		machines = append(machines, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := time.Now()
	for _, item := range machines {
		reasons := []string{}
		severity := "medium"
		if item.latestValue != nil && item.minValue != nil {
			value, _ := decimal.NewFromString(*item.latestValue)
			minimum, _ := decimal.NewFromString(*item.minValue)
			if value.LessThan(minimum) {
				reasons = append(reasons, fmt.Sprintf("reading %s is below the minimum %s", *item.latestValue, *item.minValue))
				severity = "high"
			}
		}
		if item.latestValue != nil && item.maxValue != nil {
			value, _ := decimal.NewFromString(*item.latestValue)
			maximum, _ := decimal.NewFromString(*item.maxValue)
			if value.GreaterThan(maximum) {
				reasons = append(reasons, fmt.Sprintf("reading %s is above the maximum %s", *item.latestValue, *item.maxValue))
				severity = "high"
			}
		}
		if item.latestStatus == "breakdown" {
			reasons = append(reasons, "latest machine status is breakdown")
			severity = "high"
		}
		if item.lastReadingAt == nil {
			reasons = append(reasons, "no telemetry readings have been received")
		} else if now.Sub(*item.lastReadingAt) > time.Duration(item.idleAfter)*time.Minute {
			reasons = append(reasons, fmt.Sprintf("no reading for %d minutes", int(now.Sub(*item.lastReadingAt).Minutes())))
		}
		if len(reasons) == 0 {
			continue
		}
		var exists bool
		if err := w.pool.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM alert_events
			WHERE tenant_id=$1 AND rule_key='machine_telemetry' AND status='open'
			  AND payload->>'machine_id'=$2)`, item.tenantID, item.id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		title := "Machine telemetry: " + item.name
		body := item.name + ": " + strings.Join(reasons, "; ") + "."
		if _, err := w.pool.Exec(ctx, `
			INSERT INTO alert_events (rule_key, severity, title, body, payload, tenant_id)
			VALUES ('machine_telemetry',$1,$2,$3,$4,$5)`,
			severity, title, body, map[string]any{"machine_id": item.id,
				"machine_name": item.name, "reasons": reasons,
				"latest_value": item.latestValue, "last_reading_at": item.lastReadingAt},
			item.tenantID); err != nil {
			return err
		}
	}
	return nil
}
