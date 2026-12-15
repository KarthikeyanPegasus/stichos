package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPIgnoresUntrustedForwardedHeader(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "198.51.100.10:4567"
	req.Header.Set("X-Forwarded-For", "203.0.113.99")

	if got := clientIP(req, nil); got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want immediate peer address", got)
	}
}

func TestClientIPUsesForwardedAddressOnlyFromTrustedProxy(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.20.0.4:443"
	req.Header.Set("X-Forwarded-For", "203.0.113.99, 198.51.100.10")

	got := clientIP(req, []string{"10.20.0.0/24"})
	if got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want rightmost untrusted forwarded address", got)
	}
}

func TestClientIPSkipsTrustedProxiesInForwardedChain(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.20.0.4:443"
	req.Header.Set("X-Forwarded-For", "198.51.100.10, 10.20.0.3")

	got := clientIP(req, []string{"10.20.0.0/24"})
	if got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want originating untrusted address", got)
	}
}

func TestClientIPPrefersCloudflareVisitorIPFromTrustedProxy(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:443"
	req.Header.Set("CF-Connecting-IP", "203.0.113.42")
	req.Header.Set("X-Forwarded-For", "172.70.1.10")

	got := clientIP(req, []string{"127.0.0.1/32"})
	if got != "203.0.113.42" {
		t.Fatalf("clientIP = %q, want stable Cloudflare client address", got)
	}
}

func TestClientIPIgnoresCloudflareHeaderFromUntrustedPeer(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "198.51.100.10:4567"
	req.Header.Set("CF-Connecting-IP", "203.0.113.42")

	got := clientIP(req, []string{"127.0.0.1/32"})
	if got != "198.51.100.10" {
		t.Fatalf("clientIP = %q, want immediate peer address", got)
	}
}
