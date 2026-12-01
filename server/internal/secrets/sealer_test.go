package secrets

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func newKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("random key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

func TestSealOpenRoundTrip(t *testing.T) {
	sealer, err := New(newKey(t))
	if err != nil {
		t.Fatalf("new sealer: %v", err)
	}
	plain := []byte(`{"api_key":"sk_live_example","region":"in"}`)
	sealed, err := sealer.Seal(plain)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !strings.HasPrefix(sealed, prefix) || strings.Contains(sealed, "sk_live_example") {
		t.Fatalf("sealed value is not opaque: %q", sealed)
	}
	opened, err := sealer.Open([]byte(sealed))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !bytes.Equal(opened, plain) {
		t.Fatalf("round trip mismatch: %s", opened)
	}
}

func TestOpenRejectsTampering(t *testing.T) {
	sealer, err := New(newKey(t))
	if err != nil {
		t.Fatalf("new sealer: %v", err)
	}
	sealed, err := sealer.Seal([]byte(`{"secret":"value"}`))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	tampered := []byte(sealed[:len(sealed)-2] + "AA")
	if _, err := sealer.Open(tampered); err == nil {
		t.Fatal("tampered ciphertext was accepted")
	}
}

func TestOpenLegacyPlaintext(t *testing.T) {
	sealer, err := New(newKey(t))
	if err != nil {
		t.Fatalf("new sealer: %v", err)
	}
	legacy := []byte(`{"api_key":"legacy"}`)
	opened, err := sealer.Open(legacy)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	if !bytes.Equal(opened, legacy) {
		t.Fatalf("legacy value changed: %s", opened)
	}
}

func TestParseKeyRejectsShortKeys(t *testing.T) {
	if _, err := ParseKey("not-a-real-key"); err == nil {
		t.Fatal("invalid key was accepted")
	}
}
