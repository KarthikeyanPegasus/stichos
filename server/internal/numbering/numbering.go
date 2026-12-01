package numbering

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Next allocates the next human-readable document number for a tenant and
// document type. The sequence is updated in the caller's transaction, so a
// rolled-back business action does not leak a number. Gaps are allowed and
// numbers are never reused, per the database specification.
func Next(ctx context.Context, tx pgx.Tx, tenantID, documentType, prefix string, padding int) (string, error) {
	if padding <= 0 {
		padding = 5
	}
	var n int64
	var effectivePrefix, effectiveSuffix string
	var effectivePadding int
	err := tx.QueryRow(ctx, `
		INSERT INTO document_sequences (tenant_id, document_type, prefix, padding, next_number)
		VALUES ($1, $2, $3, $4, 1)
		ON CONFLICT (tenant_id, document_type, fiscal_period)
		DO UPDATE SET next_number = document_sequences.next_number + 1,
		              updated_at = now()
		RETURNING prefix, suffix, padding, next_number`,
		tenantID, documentType, prefix, padding,
	).Scan(&effectivePrefix, &effectiveSuffix, &effectivePadding, &n)
	if err != nil {
		return "", err
	}
	if effectivePadding <= 0 {
		effectivePadding = padding
	}
	return fmt.Sprintf("%s%0*d%s", effectivePrefix, effectivePadding, n, effectiveSuffix), nil
}
