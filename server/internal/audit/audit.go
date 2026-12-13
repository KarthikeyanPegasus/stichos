package audit

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Entry is one append-only audit record. Sensitive values must already be
// redacted by the caller.
type Entry struct {
	TenantID      *string
	ActorUserID   *string
	Action        string
	EntityType    string
	EntityID      *string
	Before        any
	After         any
	Reason        string
	CorrelationID string
	IPHash        string
	Metadata      map[string]any
}

// Execer is satisfied by both *pgxpool.Pool and pgx.Tx so audit rows can be
// written in the same transaction as the business change.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Record appends an audit row.
func Record(ctx context.Context, db Execer, e Entry) error {
	var before, after []byte
	if e.Before != nil {
		before, _ = json.Marshal(e.Before)
	}
	if e.After != nil {
		after, _ = json.Marshal(e.After)
	}
	meta := e.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	metaJSON, _ := json.Marshal(meta)

	_, err := db.Exec(ctx, `
		INSERT INTO audit_logs
			(tenant_id, actor_user_id, action, entity_type, entity_id,
			 before_json, after_json, reason, correlation_id, ip_hash, metadata)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		e.TenantID, e.ActorUserID, e.Action, e.EntityType, e.EntityID,
		jsonValue(before), jsonValue(after), e.Reason, e.CorrelationID, e.IPHash, string(metaJSON),
	)
	return err
}

// pgx encodes []byte as PostgreSQL bytea. JSONB parameters must be sent as
// text so PostgreSQL can parse their JSON representation.
func jsonValue(raw []byte) any {
	if raw == nil {
		return nil
	}
	return string(raw)
}

// RecordPool is a convenience for non-transactional audit events.
func RecordPool(ctx context.Context, pool *pgxpool.Pool, e Entry) error {
	return Record(ctx, pool, e)
}
