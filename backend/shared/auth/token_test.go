package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const testSecret = "test-only-secret-012345678901234567890123456789"

func validClaims() Claims {
	id := uuid.NewString()
	now := time.Now()
	return Claims{SessionVersion: 1, UserID: id, Email: "user@example.com", Role: RoleEditor, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "auth", Subject: id, Audience: jwt.ClaimStrings{"helmsman"}, IssuedAt: jwt.NewNumericDate(now.Add(-time.Minute)),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}}
}

func TestTokenRoundTrip(t *testing.T) {
	for _, role := range []string{RoleViewer, RoleEditor, RoleAdmin} {
		id := uuid.NewString()
		token, err := IssueToken(testSecret, "auth", "helmsman", id, "user@example.com", role, time.Hour, 1)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := ParseToken(token, testSecret, "auth", "helmsman")
		if err != nil || claims.UserID != id || claims.Role != role {
			t.Fatalf("claims=%+v err=%v", claims, err)
		}
	}
}

func TestRejectInvalidTokens(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Claims)
		method jwt.SigningMethod
		key    interface{}
	}{
		{"legacy session", func(c *Claims) { c.SessionVersion = 0 }, nil, nil},
		{"negative session version", func(c *Claims) { c.SessionVersion = -1 }, nil, nil},
		{"missing expiration", func(c *Claims) { c.ExpiresAt = nil }, nil, nil},
		{"expired", func(c *Claims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }, nil, nil},
		{"missing issued at", func(c *Claims) { c.IssuedAt = nil }, nil, nil},
		{"future issued at", func(c *Claims) { c.IssuedAt = jwt.NewNumericDate(time.Now().Add(time.Hour)) }, nil, nil},
		{"future not before", func(c *Claims) { c.NotBefore = jwt.NewNumericDate(time.Now().Add(time.Hour)) }, nil, nil},
		{"wrong issuer", func(c *Claims) { c.Issuer = "other" }, nil, nil},
		{"missing issuer", func(c *Claims) { c.Issuer = "" }, nil, nil},
		{"wrong audience", func(c *Claims) { c.Audience = jwt.ClaimStrings{"other"} }, nil, nil},
		{"missing audience", func(c *Claims) { c.Audience = nil }, nil, nil},
		{"invalid identity", func(c *Claims) { c.UserID = "all"; c.Subject = "all" }, nil, nil},
		{"nil identity", func(c *Claims) { c.UserID = uuid.Nil.String(); c.Subject = c.UserID }, nil, nil},
		{"missing subject", func(c *Claims) { c.Subject = "" }, nil, nil},
		{"wrong subject", func(c *Claims) { c.Subject = uuid.NewString() }, nil, nil},
		{"unknown role", func(c *Claims) { c.Role = "superuser" }, nil, nil},
		{"missing role", func(c *Claims) { c.Role = "" }, nil, nil},
		{"missing email", func(c *Claims) { c.Email = "" }, nil, nil},
		{"expiration before issuance", func(c *Claims) {
			c.IssuedAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
			c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-2 * time.Hour))
		}, nil, nil},
		{"wrong signing key", nil, nil, []byte(strings.Repeat("x", 48))},
		{"HS384", nil, jwt.SigningMethodHS384, nil},
		{"HS512", nil, jwt.SigningMethodHS512, nil},
		{"unsigned", nil, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := validClaims()
			if tc.change != nil {
				tc.change(&c)
			}
			method, key := tc.method, tc.key
			if method == nil {
				method = jwt.SigningMethodHS256
			}
			if key == nil {
				key = []byte(testSecret)
			}
			token, err := jwt.NewWithClaims(method, c).SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseToken(token, testSecret, "auth", "helmsman"); err == nil {
				t.Fatal("invalid token accepted")
			}
		})
	}
	for _, raw := range []string{"", "invalid", "a.b.c"} {
		if _, err := ParseToken(raw, testSecret, "auth", "helmsman"); err == nil {
			t.Fatal("malformed token accepted")
		}
	}
	if _, err := IssueToken("secret", "auth", "helmsman", uuid.NewString(), "u@example.com", RoleViewer, time.Hour, 1); err == nil {
		t.Fatal("weak key accepted")
	}
	if _, err := IssueToken(testSecret, "auth", "helmsman", "all", "u@example.com", RoleViewer, time.Hour, 1); err == nil {
		t.Fatal("invalid identity issued")
	}
}

func TestIssueRejectsInvalidSessionVersions(t *testing.T) {
	for _, version := range []int64{0, -1} {
		if _, err := IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "user@example.test", RoleEditor, time.Hour, version); err == nil {
			t.Fatal("invalid session version issued")
		}
	}
}

func TestProjectHistoryUsesProjectReadAndWriteScopes(t *testing.T) {
	for _, path := range []string{"/api/v1/projects/id/revisions", "/api/v1/projects/id/revisions/1"} {
		if RequiredScope("GET", path) != "projects:read" {
			t.Fatal("history read scope changed", path)
		}
	}
	if RequiredScope("POST", "/api/v1/projects/id/revisions/1/restore") != "projects:write" {
		t.Fatal("restore does not require write scope")
	}
}

func TestSavedBundleDownloadAndMutationScopes(t *testing.T) {
	for _, tc := range []struct{ method, path, scope string }{
		{"POST", "/api/v1/projects/id/bundles", "projects:write"},
		{"GET", "/api/v1/project-bundles/id", "projects:read"},
		{"GET", "/api/v1/project-bundles/id/download", "artifacts:read"},
		{"DELETE", "/api/v1/project-bundles/id", "projects:write"},
	} {
		if RequiredScope(tc.method, tc.path) != tc.scope {
			t.Fatal("wrong saved package scope", tc)
		}
	}
}
