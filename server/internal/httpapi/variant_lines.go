package httpapi

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// variantSnapshot carries the catalogue identity along with a snapshot of the
// size/colour attributes captured on the commercial document.
type variantSnapshot struct {
	ProductID   string
	VariantID   string
	VariantCode string
	Size        string
	Color       string
	Description string
}

type variantQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// resolveVariantFields validates an optional product/variant reference against
// the tenant catalogue and returns the snapshot stored on order/invoice lines.
// Free-text lines with no product or variant remain supported.
func resolveVariantFields(ctx context.Context, q variantQueryer, tenantID, productID, variantID, size, color string) (variantSnapshot, error) {
	productID = strings.TrimSpace(productID)
	variantID = strings.TrimSpace(variantID)
	size = strings.TrimSpace(size)
	color = strings.TrimSpace(color)
	snapshot := variantSnapshot{Size: size, Color: color}

	if variantID != "" {
		if _, err := uuid.Parse(variantID); err != nil {
			return snapshot, invalid("variant_id", "INVALID", "Select a valid product variant.")
		}
		var variantProduct, variantCode, variantSize, variantColor, productName string
		err := q.QueryRow(ctx, `
			SELECT pv.product_id::text, COALESCE(pv.variant_code,''), COALESCE(pv.size,''),
			       COALESCE(pv.color,''), p.name
			FROM product_variants pv
			JOIN products p ON p.tenant_id=pv.tenant_id AND p.id=pv.product_id
			WHERE pv.tenant_id=$1 AND pv.id=$2 AND pv.status='active' AND p.status='active'`,
			tenantID, variantID).Scan(&variantProduct, &variantCode, &variantSize, &variantColor, &productName)
		if err == pgx.ErrNoRows {
			return snapshot, invalid("variant_id", "NOT_FOUND", "Product variant was not found or is inactive.")
		}
		if err != nil {
			return snapshot, err
		}
		if productID != "" && productID != variantProduct {
			return snapshot, invalid("variant_id", "MISMATCH", "Variant does not belong to the selected product.")
		}
		snapshot.ProductID = variantProduct
		snapshot.VariantID = variantID
		snapshot.VariantCode = variantCode
		snapshot.Size = variantSize
		snapshot.Color = variantColor
		snapshot.Description = composeVariantDescription(productName, variantCode, variantSize, variantColor)
		return snapshot, nil
	}

	if productID != "" {
		if _, err := uuid.Parse(productID); err != nil {
			return snapshot, invalid("product_id", "INVALID", "Select a valid product.")
		}
		var productName string
		err := q.QueryRow(ctx, `
			SELECT name FROM products WHERE tenant_id=$1 AND id=$2 AND status='active'`,
			tenantID, productID).Scan(&productName)
		if err == pgx.ErrNoRows {
			return snapshot, invalid("product_id", "NOT_FOUND", "Product was not found or is inactive.")
		}
		if err != nil {
			return snapshot, err
		}
		snapshot.ProductID = productID
		snapshot.Description = composeVariantDescription(productName, "", size, color)
	}
	return snapshot, nil
}

func optionalString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func composeVariantDescription(productName, variantCode, size, color string) string {
	var attributes []string
	if variantCode != "" {
		attributes = append(attributes, variantCode)
	}
	if size != "" {
		attributes = append(attributes, "Size "+size)
	}
	if color != "" {
		attributes = append(attributes, "Colour "+color)
	}
	if len(attributes) == 0 {
		return productName
	}
	return strings.TrimSpace(productName) + " (" + strings.Join(attributes, ", ") + ")"
}
