package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	"io"
	"net/http"
	"strings"
	"time"
)

var ErrResolverUnavailable = errors.New("credential resolver unavailable")
var AllowedScopes = []string{"projects:read", "projects:write", "jobs:read", "jobs:write", "artifacts:read", "teams:read", "teams:write", "templates:read", "templates:write", "topology:read", "generation:write", "execution:run", "catalog:read"}

func ValidScope(scope string) bool {
	for _, s := range AllowedScopes {
		if s == scope {
			return true
		}
	}
	return false
}
func HasScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s == want {
			return true
		}
	}
	return false
}
func RequiredScope(method, path string) string {
	write := method != "GET" && method != "HEAD"
	suffix := "read"
	if write {
		suffix = "write"
	}
	for _, name := range []string{"projects", "jobs", "teams", "templates"} {
		if path == "/api/v1/"+name || strings.HasPrefix(path, "/api/v1/"+name+"/") {
			return name + ":" + suffix
		}
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/project-bundles/"):
		if !write && strings.HasSuffix(path, "/download") {
			return "artifacts:read"
		}
		return "projects:" + suffix
	case strings.HasPrefix(path, "/api/v1/artifacts/"):
		return "artifacts:read"
	case path == "/api/v1/validate" || path == "/api/v1/analyze":
		return "topology:read"
	case path == "/api/v1/generate":
		return "generation:write"
	case path == "/api/v1/execution/capabilities":
		return "jobs:read"
	case path == "/api/v1/apply":
		return "execution:run"
	case path == "/api/v1/catalog":
		return "catalog:read"
	}
	return ""
}
func TokenHash(raw string) string {
	v := sha256.Sum256([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(v[:])
}
func ServiceProof(raw, secret string) (string, error) {
	return CredentialProof(raw, secret, "helmsman-api-token-resolver")
}
func CredentialProof(raw, secret, audience string) (string, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{ID: uuid.NewString(), Issuer: "helmsman-services", Subject: TokenHash(raw), Audience: jwt.ClaimStrings{audience}, ExpiresAt: jwt.NewNumericDate(now.Add(10 * time.Second)), IssuedAt: jwt.NewNumericDate(now)}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}
func VerifyServiceProof(raw, proof, secret string) error {
	return VerifyCredentialProof(raw, proof, secret, "helmsman-api-token-resolver")
}
func VerifyCredentialProof(raw, proof, secret, audience string) error {
	c := &jwt.RegisteredClaims{}
	t, e := jwt.ParseWithClaims(proof, c, func(*jwt.Token) (any, error) { return []byte(secret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithIssuer("helmsman-services"), jwt.WithAudience(audience))
	if e != nil || !t.Valid || c.Subject != TokenHash(raw) || c.IssuedAt == nil || c.ExpiresAt == nil || !c.ExpiresAt.After(c.IssuedAt.Time) || c.ExpiresAt.Sub(c.IssuedAt.Time) > 10*time.Second {
		return errors.New("invalid service proof")
	}
	return nil
}
func IssueAPIProof(c Claims, secret string) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
}
func ResolveAPI(ctx context.Context, raw, secret, issuer, audience string) (*Claims, error) {
	if len(raw) != 83 {
		return nil, errors.New("invalid API credential")
	}
	var settings struct {
		URL string `env:"AUTH_INTERNAL_URL" env-default:"http://helmsman-auth:8081"`
	}
	if e := envconfig.Read(&settings); e != nil {
		return nil, ErrResolverUnavailable
	}
	endpoint := settings.URL
	proof, e := ServiceProof(raw, secret)
	if e != nil {
		return nil, e
	}
	body, _ := json.Marshal(map[string]string{"token": raw})
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(endpoint, "/")+"/internal/api-tokens/resolve", bytes.NewReader(body))
	if e != nil {
		return nil, ErrResolverUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+proof)
	telemetry.Inject(req)
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return nil, ErrResolverUnavailable
	}
	defer cleanup.Close(resp.Body)
	if resp.StatusCode >= 500 || resp.StatusCode == 429 {
		return nil, ErrResolverUnavailable
	}
	if resp.StatusCode != 200 {
		return nil, errors.New("invalid API credential")
	}
	var result struct {
		Proof string `json:"proof"`
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&result); e != nil {
		return nil, ErrResolverUnavailable
	}
	c, e := ParseToken(result.Proof, secret, issuer, audience)
	if e != nil || c.APITokenID == "" || len(c.Scopes) == 0 {
		return nil, errors.New("invalid credential proof")
	}
	for _, s := range c.Scopes {
		if !ValidScope(s) {
			return nil, errors.New("invalid credential scope")
		}
	}
	return c, nil
}
