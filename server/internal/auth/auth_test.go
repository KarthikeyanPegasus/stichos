package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == "" || hash == "correct horse battery staple" {
		t.Fatal("password was not hashed")
	}
	if !CheckPassword(hash, "correct horse battery staple") {
		t.Fatal("expected password to verify")
	}
	if CheckPassword(hash, "wrong password") {
		t.Fatal("wrong password verified")
	}
	if CheckPassword("", "anything") {
		t.Fatal("empty hash verified")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("expected short password to fail")
	}
	if err := ValidatePassword(strings.Repeat("x", 73)); err == nil {
		t.Fatal("expected over-long password to fail")
	}
	if err := ValidatePassword("longenough"); err != nil {
		t.Fatalf("expected password to pass: %v", err)
	}
}

func TestPKCEChallengeRFCVector(t *testing.T) {
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := PKCEChallenge(verifier); got != want {
		t.Fatalf("PKCE challenge = %q, want %q", got, want)
	}
}

func TestSessionTokenAndHash(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatalf("new session token: %v", err)
	}
	if len(token) < 40 {
		t.Fatalf("token too short: %d", len(token))
	}
	if hash == token || HashToken(token) != hash {
		t.Fatal("session token hash is not stable")
	}
}

func TestGoogleOIDCVerify(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := big.NewInt(int64(key.PublicKey.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kid": "test-key",
				"kty": "RSA",
				"alg": "RS256",
				"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(e),
			}},
		})
	}))
	defer jwks.Close()

	const (
		clientID = "client-123.apps.googleusercontent.com"
		issuer   = "https://accounts.google.com"
	)
	verifier := NewGoogleOIDC(clientID, issuer, jwks.URL)

	sign := func(claims jwt.MapClaims) string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "test-key"
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}
		return signed
	}

	validClaims := jwt.MapClaims{
		"iss":            issuer,
		"aud":            clientID,
		"sub":            "google-subject-1",
		"email":          "Owner@Example.com",
		"email_verified": true,
		"name":           "Owner Name",
		"picture":        "https://example.com/avatar.png",
		"iat":            time.Now().Add(-time.Minute).Unix(),
		"exp":            time.Now().Add(5 * time.Minute).Unix(),
	}

	claims, err := verifier.Verify(context.Background(), sign(validClaims))
	if err != nil {
		t.Fatalf("verify valid token: %v", err)
	}
	if claims.Subject != "google-subject-1" || claims.Email != "owner@example.com" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if !claims.EmailVerified || claims.Name != "Owner Name" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	unverified := cloneClaims(validClaims)
	unverified["email_verified"] = false
	if _, err := verifier.Verify(context.Background(), sign(unverified)); err != ErrEmailNotVerified {
		t.Fatalf("expected ErrEmailNotVerified, got %v", err)
	}

	wrongAudience := cloneClaims(validClaims)
	wrongAudience["aud"] = "someone-else"
	if _, err := verifier.Verify(context.Background(), sign(wrongAudience)); err == nil {
		t.Fatal("expected audience mismatch to fail")
	}

	expired := cloneClaims(validClaims)
	expired["exp"] = time.Now().Add(-time.Hour).Unix()
	if _, err := verifier.Verify(context.Background(), sign(expired)); err == nil {
		t.Fatal("expected expired token to fail")
	}
}

func cloneClaims(in jwt.MapClaims) jwt.MapClaims {
	out := jwt.MapClaims{}
	for k, v := range in {
		out[k] = v
	}
	return out
}
