package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/ratelimit"
)

func TestAuthEndpointsUseConfiguredLimiter(t *testing.T) {
	env := newTestEnvWithLimiter(t, nil, nil, ratelimit.NewMemory(2, time.Minute))
	env.register(t, "limited@sewio.test", "SuperSecret123", "Limited", "Limited Works")
	for i := 0; i < 2; i++ {
		resp, _ := env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
			"email": "limited@sewio.test", "password": "wrong-password",
		})
		want := http.StatusUnauthorized
		if i == 1 {
			want = http.StatusTooManyRequests
		}
		if resp.StatusCode != want {
			t.Fatalf("attempt %d status = %d, want %d", i+1, resp.StatusCode, want)
		}
	}
}
