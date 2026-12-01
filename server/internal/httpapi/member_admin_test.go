package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestUserAndRoleAdministration(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "rbacadmin@sewio.test", "SuperSecret123", "RBAC Owner", "RBAC Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID

	resp, body := env.do(t, http.MethodGet, "/api/v1/roles", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("roles: %d %s", resp.StatusCode, body)
	}
	var rolesOut struct {
		Data []tenantRole `json:"data"`
	}
	_ = json.Unmarshal(body, &rolesOut)
	roleIDs := map[string]string{}
	for _, role := range rolesOut.Data {
		roleIDs[role.Code] = role.ID
	}
	if len(rolesOut.Data) < 9 || roleIDs["owner"] == "" || roleIDs["worker"] == "" {
		t.Fatalf("unexpected seeded roles: %+v", rolesOut.Data)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/permissions", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"users.manage"`) {
		t.Fatalf("permissions: %d %s", resp.StatusCode, body)
	}

	// Owner cannot strip the workspace's last owner role.
	resp, body = env.do(t, http.MethodGet, "/api/v1/members", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("members: %d %s", resp.StatusCode, body)
	}
	var membersOut struct {
		Data []tenantMember `json:"data"`
	}
	_ = json.Unmarshal(body, &membersOut)
	if len(membersOut.Data) != 1 {
		t.Fatalf("members: %+v", membersOut.Data)
	}
	ownerMembership := membersOut.Data[0].MembershipID
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+ownerMembership+"/roles", token, map[string]any{
		"role_ids": []string{roleIDs["worker"]},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LAST_OWNER") {
		t.Fatalf("last owner guard: %d %s", resp.StatusCode, body)
	}

	// Custom role CRUD.
	resp, body = env.do(t, http.MethodPost, "/api/v1/roles", token, map[string]any{
		"code": "auditor", "name": "Auditor", "description": "Read-only audit role",
		"permissions": []string{"reports.view", "inventory.view", "audit.view"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role: %d %s", resp.StatusCode, body)
	}
	var roleOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &roleOut)
	auditorID := roleOut.Data.ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/roles", token, map[string]any{
		"code": "owner", "name": "Duplicate", "permissions": []string{"reports.view"},
	})
	if resp.StatusCode < 400 {
		t.Fatalf("duplicate role should fail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/roles/"+roleIDs["owner"], token, map[string]any{
		"name": "Hacked", "permissions": []string{"reports.view"},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("system role update: %d %s", resp.StatusCode, body)
	}

	// Add a second member directly, then manage their roles and status.
	second := env.register(t, "rbacmember@sewio.test", "SuperSecret123", "RBAC Member", "Member Home")
	resp, body = env.do(t, http.MethodGet, "/api/v1/auth/me", second.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second me: %d %s", resp.StatusCode, body)
	}
	var secondMe struct {
		Data struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &secondMe)
	if _, err := env.pool.Exec(context.Background(), `
		INSERT INTO tenant_memberships (tenant_id, user_id, status) VALUES ($1,$2,'active')`,
		tenantID, secondMe.Data.User.ID); err != nil {
		t.Fatalf("membership: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/members", token, nil)
	_ = json.Unmarshal(body, &membersOut)
	var memberID string
	for _, member := range membersOut.Data {
		if member.UserID == secondMe.Data.User.ID {
			memberID = member.MembershipID
		}
	}
	if memberID == "" {
		t.Fatalf("second member missing: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+memberID+"/roles", token, map[string]any{
		"role_ids": []string{auditorID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set roles: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/roles/"+auditorID, token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "IN_USE") {
		t.Fatalf("delete role in use: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+memberID+"/suspend", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("suspend: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+memberID+"/activate", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate: %d %s", resp.StatusCode, body)
	}

	// RBAC: a worker cannot administer users or roles.
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+memberID+"/roles", token, map[string]any{
		"role_ids": []string{roleIDs["worker"]},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set worker role: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": "rbacmember@sewio.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("member login: %d %s", resp.StatusCode, body)
	}
	var loginOut struct {
		Data struct {
			SessionToken string `json:"session_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &loginOut)
	memberToken := loginOut.Data.SessionToken
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/select-tenant", memberToken, map[string]any{"tenant_id": tenantID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("select tenant: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/roles", memberToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("worker roles access: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+memberID+"/roles", memberToken, map[string]any{
		"role_ids": []string{roleIDs["owner"]},
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("worker role assignment: %d %s", resp.StatusCode, body)
	}

	// Clean up: reassign, delete role, remove member.
	resp, body = env.do(t, http.MethodPost, "/api/v1/members/"+memberID+"/roles", token, map[string]any{
		"role_ids": []string{roleIDs["sales"]},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reassign: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/roles/"+auditorID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete role: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/members/"+memberID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("remove member: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/members/"+ownerMembership, token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "SELF") {
		t.Fatalf("self removal guard: %d %s", resp.StatusCode, body)
	}
}
