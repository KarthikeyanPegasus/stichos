package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/observability"
)

func (a *API) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.ErrorContext(r.Context(), "panic recovered", "panic", rec)
				writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (a *API) correlation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 100 {
			var b [12]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Correlation-ID", id)
		ctx := context.WithValue(r.Context(), correlationKey, id)
		ctx = observability.WithCorrelationID(ctx, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *API) logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		lw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(lw, r)
		duration := time.Since(start)
		path := strings.TrimSpace(strings.TrimPrefix(r.Pattern, r.Method+" "))
		if path == "" {
			path = normalizePath(r.URL.Path)
		}
		a.metrics.Observe(r.Method, path, lw.status, duration)
		slog.InfoContext(r.Context(), "http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", lw.status,
			"duration_ms", duration.Milliseconds(),
			"correlation_id", correlationID(r.Context()),
			"trace_id", traceID(r.Context()),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (a *API) trace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceParent := r.Header.Get("traceparent")
		id := ""
		if parts := strings.Split(traceParent, "-"); len(parts) == 4 && len(parts[1]) == 32 {
			id = parts[1]
		}
		if id == "" {
			var b [16]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Trace-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), traceKey, id)))
	})
}

func traceID(ctx context.Context) string {
	if v, ok := ctx.Value(traceKey).(string); ok {
		return v
	}
	return ""
}

var uuidSegment = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func normalizePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if uuidSegment.MatchString(part) || isNumeric(part) {
			parts[i] = "{id}"
		}
	}
	return strings.Join(parts, "/")
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (a *API) cors(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(a.cfg.AllowedOrigin))
	for _, o := range a.cfg.AllowedOrigin {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Idempotency-Key, X-Requested-With, X-Request-ID, X-CSRF-Token, If-Match, Mcp-Session-Id, MCP-Protocol-Version")
			w.Header().Set("Access-Control-Expose-Headers", "X-Correlation-ID, X-Cache, Mcp-Session-Id")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-site")
		w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
		if a.cfg.Environment == "production" {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) auth(next func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		viaCookie := false
		if token == "" {
			if c, err := r.Cookie(sessionCookie); err == nil {
				token = c.Value
				viaCookie = true
			}
		}
		if token == "" {
			a.fail(w, r, identity.ErrUnauthenticated)
			return
		}
		if viaCookie && unsafeMethod(r.Method) && !validCSRF(r) {
			writeError(w, r, http.StatusForbidden, "CSRF_INVALID", "A valid CSRF token is required.")
			return
		}
		principal, err := a.identity.Authenticate(r.Context(), token)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if !a.gateFeature(w, r, principal) {
			return
		}
		next(w, r, principal)
	}
}

// metricsAuth restricts Prometheus metrics to an explicit scrape token,
// platform-admin Bearer sessions, or direct loopback scrapes that did not pass
// through a reverse proxy. Public ingress requests are rejected.
func (a *API) metricsAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if expected := a.cfg.MetricsToken; expected != "" {
			provided := bearerToken(r)
			if provided == "" {
				provided = strings.TrimSpace(r.Header.Get("X-Metrics-Token"))
			}
			if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1 {
				next.ServeHTTP(w, r)
				return
			}
		}
		if token := bearerToken(r); token != "" {
			if principal, err := a.identity.Authenticate(r.Context(), token); err == nil && principal.PlatformAdmin {
				next.ServeHTTP(w, r)
				return
			}
		}
		peer := r.RemoteAddr
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			peer = host
		}
		ip := net.ParseIP(peer)
		if ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == "" {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Metrics are restricted to trusted scrapers or platform administrators.")
	})
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	return ""
}

func requireTenant(w http.ResponseWriter, r *http.Request, p identity.Principal) bool {
	if p.ActiveTenant == nil {
		writeError(w, r, http.StatusConflict, "TENANT_REQUIRED", "Select a workspace before continuing.")
		return false
	}
	return true
}

func requirePermission(w http.ResponseWriter, r *http.Request, p identity.Principal, permission string) bool {
	if !p.Can(permission) {
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
		return false
	}
	return true
}

func hashIP(ip string) string {
	sum := sha256.Sum256([]byte(ip))
	return hex.EncodeToString(sum[:])
}

func unsafeMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func validCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(csrfCookie)
	if err != nil || cookie.Value == "" {
		return false
	}
	header := r.Header.Get("X-CSRF-Token")
	if header == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) == 1
}

func clientIP(r *http.Request, trustedProxyCIDRs []string) string {
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		peer = host
	}
	peerIP := net.ParseIP(peer)
	if peerIP == nil || !inTrustedProxyCIDRs(peerIP, trustedProxyCIDRs) {
		return peer
	}

	// Cloudflare overwrites CF-Connecting-IP with the real visitor address.
	// Prefer it over the X-Forwarded-For chain, whose rightmost entry can be a
	// rotating Cloudflare edge address and would otherwise fragment rate-limit
	// keys across edge nodes.
	if cfIP := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); cfIP != nil {
		return cfIP.String()
	}

	// A trusted proxy must append the address of its immediate client to the
	// right of X-Forwarded-For. Walk from the trusted peer toward the client,
	// skipping trusted proxies and stopping at the first untrusted address.
	for _, candidate := range reverseCommaSeparated(r.Header.Get("X-Forwarded-For")) {
		ip := net.ParseIP(strings.TrimSpace(candidate))
		if ip == nil {
			continue
		}
		if !inTrustedProxyCIDRs(ip, trustedProxyCIDRs) {
			return ip.String()
		}
	}
	return peer
}

func reverseCommaSeparated(value string) []string {
	parts := strings.Split(value, ",")
	for left, right := 0, len(parts)-1; left < right; left, right = left+1, right-1 {
		parts[left], parts[right] = parts[right], parts[left]
	}
	return parts
}

func inTrustedProxyCIDRs(ip net.IP, cidrs []string) bool {
	for _, cidr := range cidrs {
		_, network, err := net.ParseCIDR(cidr)
		if err == nil && network.Contains(ip) {
			return true
		}
	}
	return false
}

// allowLoginAttempt adds a per-email throttle on top of the per-IP limiter so
// credential stuffing cannot spread across many source addresses.
func (a *API) allowLoginAttempt(ctx context.Context, email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return true
	}
	return a.limiter.Allow(ctx, "login-email:"+email)
}

func (a *API) rateLimited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.limiter.Allow(r.Context(), clientIP(r, a.cfg.TrustedProxyCIDRs)) {
			writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts. Try again shortly.")
			return
		}
		next(w, r)
	}
}

// trackingRateLimited applies dedicated per-IP and per-token limits to public
// open/click tracking endpoints without affecting authentication limits.
func (a *API) trackingRateLimited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r, a.cfg.TrustedProxyCIDRs)
		token := r.PathValue("token")
		rejected := false
		if a.trackingIPLimiter != nil && !a.trackingIPLimiter.Allow(r.Context(), "ip:"+ip) {
			rejected = true
			observability.IncCounter("sewio_tracking_rate_limited_total", map[string]string{"scope": "ip"}, 1)
		} else if token != "" && a.trackingTokenLimiter != nil && !a.trackingTokenLimiter.Allow(r.Context(), "token:"+token) {
			rejected = true
			observability.IncCounter("sewio_tracking_rate_limited_total", map[string]string{"scope": "token"}, 1)
		}
		if rejected {
			writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "Too many tracking requests. Try again shortly.")
			return
		}
		next(w, r)
	}
}
