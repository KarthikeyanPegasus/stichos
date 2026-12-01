package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestMFAFlow(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "mfa@sewio.test", "SuperSecret123", "MFA Owner", "MFA Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/auth/mfa/setup", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	var setup struct {
		Data struct {
			Secret string `json:"secret"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &setup)
	if setup.Data.Secret == "" {
		t.Fatal("missing MFA secret")
	}
	code, err := totp.GenerateCode(setup.Data.Secret, time.Now())
	if err != nil {
		t.Fatalf("generate code: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/mfa/enable", token, map[string]string{"code": code})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "mfa@sewio.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), "MFA_REQUIRED") {
		t.Fatalf("login without MFA: %d %s", resp.StatusCode, body)
	}
	code, _ = totp.GenerateCode(setup.Data.Secret, time.Now())
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "mfa@sewio.test", "password": "SuperSecret123", "mfa_code": code,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login with MFA: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/mfa/disable", token, map[string]string{"password": "SuperSecret123"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "mfa@sewio.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login after disable: %d %s", resp.StatusCode, body)
	}
}
