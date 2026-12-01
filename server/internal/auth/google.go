package auth

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrGoogleNotConfigured = errors.New("google sign-in is not configured")
	ErrInvalidGoogleToken  = errors.New("invalid google identity token")
	ErrEmailNotVerified    = errors.New("google account email is not verified")
)

// GoogleClaims is the subset of an OIDC ID token Sewio relies on.
type GoogleClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
	HostedDomain  string
}

// GoogleVerifier validates Google ID tokens. It is an interface so tests can
// substitute a deterministic verifier without network access.
type GoogleVerifier interface {
	Verify(ctx context.Context, rawIDToken string) (GoogleClaims, error)
}

// GoogleOIDC verifies ID tokens against Google's published JWKS.
type GoogleOIDC struct {
	ClientID string
	Issuer   string
	JWKSURL  string
	HTTP     *http.Client

	mu         sync.Mutex
	keys       map[string]*rsa.PublicKey
	lastFetch  time.Time
	refreshMin time.Duration
}

func NewGoogleOIDC(clientID, issuer, jwksURL string) *GoogleOIDC {
	return &GoogleOIDC{
		ClientID:   clientID,
		Issuer:     issuer,
		JWKSURL:    jwksURL,
		HTTP:       &http.Client{Timeout: 10 * time.Second},
		refreshMin: 15 * time.Minute,
	}
}

func (g *GoogleOIDC) Verify(ctx context.Context, rawIDToken string) (GoogleClaims, error) {
	var claims GoogleClaims

	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(g.Issuer),
		jwt.WithAudience(g.ClientID),
		jwt.WithLeeway(30*time.Second),
		jwt.WithExpirationRequired(),
	)

	parsed, err := parser.Parse(rawIDToken, func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			return nil, fmt.Errorf("%w: missing key id", ErrInvalidGoogleToken)
		}
		return g.key(ctx, kid)
	})
	if err != nil {
		return claims, fmt.Errorf("%w: %v", ErrInvalidGoogleToken, err)
	}

	mapClaims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return claims, ErrInvalidGoogleToken
	}

	claims.Subject, _ = mapClaims["sub"].(string)
	claims.Email, _ = mapClaims["email"].(string)
	claims.Name, _ = mapClaims["name"].(string)
	claims.Picture, _ = mapClaims["picture"].(string)
	claims.HostedDomain, _ = mapClaims["hd"].(string)
	claims.EmailVerified = boolClaim(mapClaims["email_verified"])

	if claims.Subject == "" || claims.Email == "" {
		return claims, fmt.Errorf("%w: missing subject or email", ErrInvalidGoogleToken)
	}
	if !claims.EmailVerified {
		return claims, ErrEmailNotVerified
	}
	claims.Email = NormalizeEmail(claims.Email)
	return claims, nil
}

func boolClaim(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true")
	default:
		return false
	}
}

func (g *GoogleOIDC) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if key, ok := g.keys[kid]; ok && time.Since(g.lastFetch) < g.refreshMin {
		return key, nil
	}
	if err := g.fetchLocked(ctx); err != nil {
		if key, ok := g.keys[kid]; ok {
			return key, nil // stale key beats a hard failure while Google is briefly unavailable
		}
		return nil, err
	}
	key, ok := g.keys[kid]
	if !ok {
		return nil, fmt.Errorf("%w: unknown signing key", ErrInvalidGoogleToken)
	}
	return key, nil
}

type jwksDocument struct {
	Keys []struct {
		Kid string `json:"kid"`
		Kty string `json:"kty"`
		Alg string `json:"alg"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

func (g *GoogleOIDC) fetchLocked(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.JWKSURL, nil)
	if err != nil {
		return err
	}
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("fetch google jwks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch google jwks: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("decode google jwks: %w", err)
	}

	keys := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		e := new(big.Int).SetBytes(eBytes)
		if !e.IsInt64() || e.Int64() > int64(^uint(0)>>1) {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: int(e.Int64())}
	}
	if len(keys) == 0 {
		return errors.New("google jwks contained no usable RSA keys")
	}
	g.keys = keys
	g.lastFetch = time.Now()
	return nil
}

// GoogleOAuth handles the authorization-code exchange with Google.
type GoogleOAuth struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	HTTP         *http.Client
}

func NewGoogleOAuth(clientID, clientSecret, redirectURL, authURL, tokenURL string) *GoogleOAuth {
	return &GoogleOAuth{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		AuthURL:      authURL,
		TokenURL:     tokenURL,
		HTTP:         &http.Client{Timeout: 15 * time.Second},
	}
}

// AuthCodeURL builds the Google consent URL for the OIDC authorization-code
// flow with PKCE.
func (g *GoogleOAuth) AuthCodeURL(state, codeChallenge string) string {
	q := url.Values{}
	q.Set("client_id", g.ClientID)
	q.Set("redirect_uri", g.RedirectURL)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("access_type", "online")
	q.Set("prompt", "select_account")
	return g.AuthURL + "?" + q.Encode()
}

type tokenResponse struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

// Exchange trades an authorization code for Google tokens and returns the ID
// token to verify.
func (g *GoogleOAuth) Exchange(ctx context.Context, code, codeVerifier string) (string, error) {
	form := url.Values{}
	form.Set("client_id", g.ClientID)
	form.Set("client_secret", g.ClientSecret)
	form.Set("code", code)
	form.Set("code_verifier", codeVerifier)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", g.RedirectURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := g.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("exchange google code: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("exchange google code: status %d", resp.StatusCode)
	}
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return "", fmt.Errorf("decode google token response: %w", err)
	}
	if tr.IDToken == "" {
		return "", errors.New("google token response did not include an id_token")
	}
	return tr.IDToken, nil
}

// PKCEChallenge derives the S256 code challenge from a verifier.
func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
