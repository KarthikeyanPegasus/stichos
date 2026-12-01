package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/secrets"
)

func TestIntegrationConfigIsEncryptedAtRest(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("random key: %v", err)
	}
	sealer, err := secrets.New(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatalf("sealer: %v", err)
	}
	api := &API{sealer: sealer}
	config := map[string]any{"api_key": "sk_live_super_secret", "webhook_secret": "whsec_123"}

	stored, err := api.encodeIntegrationConfig(config)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if strings.Contains(string(stored), "sk_live_super_secret") || strings.Contains(string(stored), "whsec_123") {
		t.Fatalf("stored config leaks credentials: %s", stored)
	}
	if !strings.Contains(string(stored), "enc:v1:") {
		t.Fatalf("stored config is not sealed: %s", stored)
	}
	decoded, err := api.decodeIntegrationConfig(stored)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded["api_key"] != "sk_live_super_secret" || decoded["webhook_secret"] != "whsec_123" {
		t.Fatalf("decoded config mismatch: %+v", decoded)
	}

	// Legacy plaintext JSON remains readable during migration.
	legacy := []byte(`{"api_key":"legacy_key"}`)
	legacyConfig, err := api.decodeIntegrationConfig(legacy)
	if err != nil || legacyConfig["api_key"] != "legacy_key" {
		t.Fatalf("legacy config: %v %+v", err, legacyConfig)
	}
}
