package main

import (
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
)

const testSecret = "test-only-secret-012345678901234567890123456789"

func TestGatewayAccessMatrix(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	cfg := &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", HTTPMaxBodyBytes: 100}
	calls := 0
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(204) })
	proxies := map[string]http.Handler{}
	for _, name := range []string{"auth", "storage", "topology", "provisioner", "executor", "catalog"} {
		proxies[name] = upstream
	}
	endpoint := newRouter(cfg, proxies)
	id := uuid.NewString()
	routes := []struct {
		method, path string
		write        bool
	}{
		{"GET", "/api/v1/projects", false}, {"GET", "/api/v1/projects/" + id, false}, {"POST", "/api/v1/projects", false},
		{"PUT", "/api/v1/projects/" + id, false}, {"DELETE", "/api/v1/projects/" + id, false},
		{"POST", "/api/v1/validate", false}, {"POST", "/api/v1/analyze", false}, {"POST", "/api/v1/generate", true},
		{"POST", "/api/v1/apply", true}, {"GET", "/api/v1/catalog", false},
	}
	for _, route := range routes {
		for _, role := range []string{"", "viewer", "editor", "admin"} {
			t.Run(route.method+route.path+role, func(t *testing.T) {
				r := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
				if role != "" {
					token, err := auth.IssueToken(testSecret, "auth", "helmsman", id, "u@example.com", role, time.Hour, 1)
					if err != nil {
						t.Fatal(err)
					}
					r.Header.Set("Authorization", "Bearer "+token)
				}
				before := calls
				w := httptest.NewRecorder()
				endpoint.ServeHTTP(w, r)
				want := 204
				if role == "" {
					want = 401
				} else if role == "viewer" && route.write {
					want = 403
				}
				if w.Code != want {
					t.Fatalf("status=%d want=%d", w.Code, want)
				}
				if want != 204 && calls != before {
					t.Fatal("unauthorized request forwarded")
				}
			})
		}
	}
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/register"} {
		r := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if w.Code != 204 {
			t.Fatal("public auth blocked")
		}
	}
	token, _ := auth.IssueToken(testSecret, "auth", "helmsman", id, "u@example.com", "editor", time.Hour, 1)
	r := httptest.NewRequest("POST", "/api/v1/apply", strings.NewReader(strings.Repeat("x", 101)))
	r.ContentLength = -1
	r.Header.Set("Authorization", "Bearer "+token)
	before := calls
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	if w.Code != 413 || calls != before {
		t.Fatal("oversized chunked request forwarded")
	}
	r = httptest.NewRequest("POST", "/api/v1/apply", nil)
	r.Header.Set("Authorization", "Bearer broken")
	before = calls
	w = httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	if w.Code != 401 || calls != before {
		t.Fatal("invalid JWT forwarded")
	}
}

func TestProxyPreservesAuthorizationAndDoesNotLeakUpstreamError(t *testing.T) {
	received := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Authorization") == "Bearer example"
		w.WriteHeader(204)
	}))
	defer upstream.Close()
	proxy := newProxy(upstream.URL)
	r := httptest.NewRequest("GET", "/api/v1/catalog", nil)
	r.Header.Set("Authorization", "Bearer example")
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, r)
	if w.Code != 204 || !received {
		t.Fatal("authorization lost at proxy")
	}
	upstream.Close()
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, r)
	if w.Code != 502 || strings.Contains(w.Body.String(), upstream.URL) {
		t.Fatal("upstream error leaked")
	}
}

func TestGatewayDoesNotExposeInternalCredentialResolvers(t *testing.T) {
	proxies := map[string]http.Handler{}
	for _, name := range []string{"auth", "storage", "topology", "provisioner", "executor", "catalog"} {
		proxies[name] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("internal endpoint was proxied") })
	}
	endpoint := newRouter(&config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", HTTPMaxBodyBytes: 4096}, proxies)
	for _, path := range []string{"/internal/sessions/verify", "/internal/api-tokens/resolve"} {
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader("{}")))
		if w.Code != 404 {
			t.Fatalf("internal endpoint exposed: %s %d", path, w.Code)
		}
	}
}
