package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// RandomToken returns a URL-safe random token with n bytes of entropy.
func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns a stable SHA-256 hex digest used to store session and
// invitation tokens. The plaintext token is never persisted.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewSessionToken returns a new opaque session token and its storage hash.
func NewSessionToken() (token string, hash string, err error) {
	token, err = RandomToken(32)
	if err != nil {
		return "", "", err
	}
	return token, HashToken(token), nil
}
