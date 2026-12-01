package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestRowLevelSecurityTenantPolicy(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	var super bool
	if err := env.pool.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname=current_user`).Scan(&super); err != nil || !super {
		t.Skip("RLS test requires a superuser test database role")
	}
	a := env.register(t, "rls-a@sewio.test", "SuperSecret123", "A", "RLS A")
	b := env.register(t, "rls-b@sewio.test", "SuperSecret123", "B", "RLS B")
	for _, item := range []struct {
		token string
		name  string
	}{{a.Data.SessionToken, "Customer A"}, {b.Data.SessionToken, "Customer B"}} {
		resp, body := env.do(t, http.MethodPost, "/api/v1/customers", item.token, map[string]any{"name": item.name})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create %s: %d %s", item.name, resp.StatusCode, body)
		}
	}
	var tenantA string
	if err := env.pool.QueryRow(ctx, `
		SELECT tenant_id FROM tenant_memberships tm JOIN users u ON u.id=tm.user_id
		WHERE u.email='rls-a@sewio.test'`).Scan(&tenantA); err != nil {
		t.Fatalf("tenant A lookup: %v", err)
	}

	if _, err := env.pool.Exec(ctx, `DO $$ BEGIN
		IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='stitchos_rls_test') THEN
			CREATE ROLE stitchos_rls_test NOLOGIN;
		END IF;
	END $$;`); err != nil {
		t.Fatalf("create RLS role: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `GRANT USAGE ON SCHEMA public TO stitchos_rls_test`); err != nil {
		t.Fatalf("grant schema: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `GRANT SELECT ON customers TO stitchos_rls_test`); err != nil {
		t.Fatalf("grant select: %v", err)
	}

	tx, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL ROLE stitchos_rls_test`); err != nil {
		t.Fatalf("set role: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantA); err != nil {
		t.Fatalf("set tenant: %v", err)
	}
	var names []string
	rows, err := tx.Query(ctx, `SELECT name FROM customers ORDER BY name`)
	if err != nil {
		t.Fatalf("query as RLS role: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("scan: %v", err)
		}
		names = append(names, name)
	}
	rows.Close()
	if len(names) != 1 || names[0] != "Customer A" {
		encoded, _ := json.Marshal(names)
		t.Fatalf("RLS returned %s, want only Customer A", encoded)
	}
}
