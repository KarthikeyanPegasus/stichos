package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type tenantRole struct {
	ID          string   `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsSystem    bool     `json:"is_system"`
	Permissions []string `json:"permissions"`
	Members     int      `json:"member_count"`
}

type tenantMember struct {
	MembershipID string     `json:"membership_id"`
	UserID       string     `json:"user_id"`
	Email        string     `json:"email"`
	DisplayName  string     `json:"display_name"`
	Phone        *string    `json:"phone,omitempty"`
	Status       string     `json:"status"`
	UserStatus   string     `json:"user_status"`
	JoinedAt     time.Time  `json:"joined_at"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	Roles        []roleRef  `json:"roles"`
}

type roleRef struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

func (a *API) listTenantRoles(ctx context.Context, tenantID string) ([]tenantRole, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT r.id, r.code, r.name, r.description, r.is_system,
		       COALESCE(array_agg(DISTINCT p.code) FILTER (WHERE p.code IS NOT NULL), '{}'),
		       (SELECT count(*) FROM membership_roles mr2 WHERE mr2.role_id=r.id)
		FROM roles r
		LEFT JOIN role_permissions rp ON rp.role_id=r.id
		LEFT JOIN permissions p ON p.id=rp.permission_id
		WHERE r.tenant_id=$1
		GROUP BY r.id ORDER BY r.is_system DESC, r.name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tenantRole{}
	for rows.Next() {
		var role tenantRole
		if err := rows.Scan(&role.ID, &role.Code, &role.Name, &role.Description, &role.IsSystem,
			&role.Permissions, &role.Members); err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

func (a *API) handleListRoles(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.view") {
		return
	}
	roles, err := a.listTenantRoles(r.Context(), p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, roles, nil)
}

func (a *API) handleListPermissions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT code, module, action, description FROM permissions ORDER BY module, action`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var code, module, action, description string
		if err := rows.Scan(&code, &module, &action, &description); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"code": code, "module": module, "action": action, "description": description})
	}
	writeData(w, http.StatusOK, out, nil)
}

func normalizePermissionCodes(codes []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(codes))
	for _, code := range codes {
		code = strings.TrimSpace(code)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	return out
}

func (a *API) validatePermissionCodes(ctx context.Context, codes []string) ([]string, error) {
	if len(codes) == 0 {
		return nil, invalid("permissions", "REQUIRED", "Select at least one permission.")
	}
	rows, err := a.pool.Query(ctx, `SELECT code FROM permissions WHERE code = ANY($1)`, codes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		found[code] = true
	}
	for _, code := range codes {
		if !found[code] && !strings.HasSuffix(code, ".*") {
			return nil, invalid("permissions", "NOT_FOUND", "Permission "+code+" was not found.")
		}
	}
	return codes, nil
}

func (a *API) handleCreateRole(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.manage") {
		return
	}
	var req struct {
		Code        string   `json:"code"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToLower(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || len(req.Code) > 60 {
		a.fail(w, r, invalid("code", "REQUIRED", "Role code is required."))
		return
	}
	if req.Name == "" || len(req.Name) > 120 {
		a.fail(w, r, invalid("name", "REQUIRED", "Role name is required."))
		return
	}
	codes, err := a.validatePermissionCodes(r.Context(), normalizePermissionCodes(req.Permissions))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO roles (tenant_id, code, name, description, is_system)
			VALUES ($1,$2,$3,$4,false) RETURNING id`,
			tenantID, req.Code, req.Name, strings.TrimSpace(req.Description)).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO role_permissions (role_id, permission_id)
			SELECT $1, id FROM permissions WHERE code = ANY($2)`, id, codes); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "role.created", EntityType: "role", EntityID: &id,
			After:         map[string]any{"code": req.Code, "permissions": codes},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			a.fail(w, r, invalid("code", "EXISTS", "A role with this code already exists."))
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateRole(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var isSystem bool
	if err := a.pool.QueryRow(r.Context(), `SELECT is_system FROM roles WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&isSystem); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if isSystem {
		a.fail(w, r, invalid("role", "SYSTEM_ROLE", "System roles cannot be modified."))
		return
	}
	codes, err := a.validatePermissionCodes(r.Context(), normalizePermissionCodes(req.Permissions))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `
			UPDATE roles SET name=COALESCE(NULLIF($3,''), name),
			       description=CASE WHEN $4='' THEN description ELSE $4 END
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, id, strings.TrimSpace(req.Name), strings.TrimSpace(req.Description))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM role_permissions WHERE role_id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO role_permissions (role_id, permission_id)
			SELECT $1, id FROM permissions WHERE code = ANY($2)`, id, codes); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "role.updated", EntityType: "role", EntityID: &id,
			After: map[string]any{"permissions": codes}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleDeleteRole(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var isSystem bool
	var members int
	if err := a.pool.QueryRow(r.Context(), `
		SELECT r.is_system, (SELECT count(*) FROM membership_roles mr WHERE mr.role_id=r.id)
		FROM roles r WHERE r.tenant_id=$1 AND r.id=$2`, tenantID, id).Scan(&isSystem, &members); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if isSystem {
		a.fail(w, r, invalid("role", "SYSTEM_ROLE", "System roles cannot be deleted."))
		return
	}
	if members > 0 {
		a.fail(w, r, invalid("role", "IN_USE", "Remove the role from members before deleting it."))
		return
	}
	if _, err := a.pool.Exec(r.Context(), `DELETE FROM roles WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleListMembers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT tm.id, u.id, u.email::text, u.display_name, u.phone, tm.status, u.status,
		       tm.joined_at, u.last_login_at,
		       COALESCE(json_agg(json_build_object('id', r.id, 'code', r.code, 'name', r.name)
		                ORDER BY r.name) FILTER (WHERE r.id IS NOT NULL), '[]')
		FROM tenant_memberships tm
		JOIN users u ON u.id=tm.user_id
		LEFT JOIN membership_roles mr ON mr.membership_id=tm.id
		LEFT JOIN roles r ON r.id=mr.role_id
		WHERE tm.tenant_id=$1
		GROUP BY tm.id, u.id
		ORDER BY u.display_name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []tenantMember{}
	for rows.Next() {
		var m tenantMember
		var rolesRaw []byte
		if err := rows.Scan(&m.MembershipID, &m.UserID, &m.Email, &m.DisplayName, &m.Phone,
			&m.Status, &m.UserStatus, &m.JoinedAt, &m.LastLoginAt, &rolesRaw); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(rolesRaw, &m.Roles)
		out = append(out, m)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSetMemberRoles(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.manage") {
		return
	}
	membershipID := r.PathValue("id")
	if _, err := uuid.Parse(membershipID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		RoleIDs []string `json:"role_ids"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.RoleIDs) == 0 {
		a.fail(w, r, invalid("role_ids", "REQUIRED", "Select at least one role."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var userID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT user_id FROM tenant_memberships WHERE tenant_id=$1 AND id=$2`,
		tenantID, membershipID).Scan(&userID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var valid int
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM roles WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		tenantID, req.RoleIDs).Scan(&valid); err != nil || valid != len(req.RoleIDs) {
		a.fail(w, r, invalid("role_ids", "NOT_FOUND", "One or more roles were not found."))
		return
	}
	removingOwner, err := a.wouldRemoveLastOwner(r.Context(), tenantID, membershipID, req.RoleIDs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if removingOwner {
		a.fail(w, r, invalid("role_ids", "LAST_OWNER", "The workspace must retain at least one owner."))
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM membership_roles WHERE membership_id=$1`, membershipID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO membership_roles (membership_id, role_id)
			SELECT $1, unnest($2::uuid[])`, membershipID, req.RoleIDs); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "member.roles_updated", EntityType: "tenant_membership", EntityID: &membershipID,
			After:         map[string]any{"user_id": userID, "role_ids": req.RoleIDs},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": "updated", "role_ids": req.RoleIDs}, nil)
}

func (a *API) wouldRemoveLastOwner(ctx context.Context, tenantID, membershipID string, roleIDs []string) (bool, error) {
	var currentlyOwner bool
	if err := a.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM membership_roles mr JOIN roles r ON r.id=mr.role_id
		              WHERE mr.membership_id=$1 AND r.tenant_id=$2 AND r.code='owner')`,
		membershipID, tenantID).Scan(&currentlyOwner); err != nil {
		return false, err
	}
	if !currentlyOwner {
		return false, nil
	}
	keepsOwner := false
	for _, roleID := range roleIDs {
		var code string
		if err := a.pool.QueryRow(ctx, `SELECT code FROM roles WHERE tenant_id=$1 AND id=$2`,
			tenantID, roleID).Scan(&code); err == nil && code == "owner" {
			keepsOwner = true
		}
	}
	if keepsOwner {
		return false, nil
	}
	var owners int
	if err := a.pool.QueryRow(ctx, `
		SELECT count(DISTINCT tm.id) FROM tenant_memberships tm
		JOIN membership_roles mr ON mr.membership_id=tm.id
		JOIN roles r ON r.id=mr.role_id
		WHERE tm.tenant_id=$1 AND tm.status='active' AND r.code='owner'`,
		tenantID).Scan(&owners); err != nil {
		return false, err
	}
	return owners <= 1, nil
}

func (a *API) handleSetMemberStatus(w http.ResponseWriter, r *http.Request, p identity.Principal, status string) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.manage") {
		return
	}
	membershipID := r.PathValue("id")
	if _, err := uuid.Parse(membershipID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var userID string
	if err := a.pool.QueryRow(r.Context(), `SELECT user_id FROM tenant_memberships WHERE tenant_id=$1 AND id=$2`,
		tenantID, membershipID).Scan(&userID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status == "suspended" && userID == p.User.ID {
		a.fail(w, r, invalid("membership", "SELF", "You cannot suspend your own membership."))
		return
	}
	if status == "suspended" {
		var ownerCount int
		var isOwner int
		_ = a.pool.QueryRow(r.Context(), `
			SELECT count(*) FROM membership_roles mr JOIN roles r ON r.id=mr.role_id
			WHERE mr.membership_id=$1 AND r.tenant_id=$2 AND r.code='owner'`,
			membershipID, tenantID).Scan(&isOwner)
		if isOwner > 0 {
			_ = a.pool.QueryRow(r.Context(), `
				SELECT count(DISTINCT tm.id) FROM tenant_memberships tm
				JOIN membership_roles mr ON mr.membership_id=tm.id
				JOIN roles r ON r.id=mr.role_id
				WHERE tm.tenant_id=$1 AND tm.status='active' AND r.code='owner'`, tenantID).Scan(&ownerCount)
			if ownerCount <= 1 {
				a.fail(w, r, invalid("membership", "LAST_OWNER", "The workspace must retain at least one active owner."))
				return
			}
		}
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE tenant_memberships SET status=$3 WHERE tenant_id=$1 AND id=$2`, tenantID, membershipID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": status}, nil)
}

func (a *API) handleRemoveMember(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "users.delete") {
		return
	}
	membershipID := r.PathValue("id")
	if _, err := uuid.Parse(membershipID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	var userID string
	if err := a.pool.QueryRow(r.Context(), `SELECT user_id FROM tenant_memberships WHERE tenant_id=$1 AND id=$2`,
		tenantID, membershipID).Scan(&userID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if userID == p.User.ID {
		a.fail(w, r, invalid("membership", "SELF", "You cannot remove your own membership."))
		return
	}
	removingOwner, err := a.wouldRemoveLastOwner(r.Context(), tenantID, membershipID, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if removingOwner {
		a.fail(w, r, invalid("membership", "LAST_OWNER", "The workspace must retain at least one owner."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM tenant_memberships WHERE tenant_id=$1 AND id=$2`,
		tenantID, membershipID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
