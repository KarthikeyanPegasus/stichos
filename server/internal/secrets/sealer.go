// Package secrets provides authenticated encryption for tenant integration
// credentials stored in the database.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const prefix = "enc:v1:"

// Sealer encrypts and decrypts small configuration payloads with AES-256-GCM.
type Sealer struct {
	aead cipher.AEAD
}

// ParseKey accepts a 32-byte key encoded as base64 (standard or URL) or hex.
func ParseKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("encryption key is empty")
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if decoded, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	return nil, errors.New("encryption key must be 32 bytes encoded as base64 or hex")
}

// New returns a sealer for a non-empty key. An empty key returns (nil, nil) so
// development environments can run without encryption; production requires it.
func New(raw string) (*Sealer, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	key, err := ParseKey(raw)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

// Seal returns a versioned, URL-safe ciphertext string.
func (s *Sealer) Seal(plain []byte) (string, error) {
	if s == nil {
		return string(plain), nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ciphertext := s.aead.Seal(nonce, nonce, plain, nil)
	return prefix + base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

// Open decrypts a value produced by Seal. Legacy plaintext is returned as-is.
func (s *Sealer) Open(stored []byte) ([]byte, error) {
	value := strings.TrimSpace(string(stored))
	if !strings.HasPrefix(value, prefix) {
		return stored, nil
	}
	if s == nil {
		return nil, errors.New("encrypted value found but no encryption key is configured")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, prefix))
	if err != nil {
		return nil, fmt.Errorf("decode sealed value: %w", err)
	}
	if len(raw) < s.aead.NonceSize() {
		return nil, errors.New("sealed value is truncated")
	}
	nonce, ciphertext := raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():]
	plain, err := s.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt sealed value: %w", err)
	}
	return plain, nil
}
