package main

import (
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
)

func TestDirectServiceAuthorization(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	secret := "test-only-secret-012345678901234567890123456789"
	cfg := &config.Config{JWTSecret: secret, JWTIssuer: "auth", JWTAudience: "helmsman"}
	endpoint := newRouter(cfg)
	for _, route := range []struct {
		method, path string
		write        bool
	}{{"POST", "/api/v1/validate", false}, {"POST", "/api/v1/analyze", false}} {
		for _, role := range []string{"", "viewer", "editor", "admin"} {
			t.Run(route.path+role, func(t *testing.T) {
				r := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
				if role != "" {
					token, err := auth.IssueToken(secret, "auth", "helmsman", uuid.NewString(), "u@example.com", role, time.Hour, 1)
					if err != nil {
						t.Fatal(err)
					}
					r.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				endpoint.ServeHTTP(w, r)
				if role == "" {
					if w.Code != 401 {
						t.Fatalf("public access status=%d", w.Code)
					}
				} else if route.write && role == "viewer" {
					if w.Code != 403 {
						t.Fatalf("viewer write status=%d", w.Code)
					}
				} else if w.Code == 401 || w.Code == 403 {
					t.Fatalf("authorized role rejected: %d", w.Code)
				}
			})
		}
	}
	r := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("health needs authentication")
	}
}
