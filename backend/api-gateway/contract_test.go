package main

import (
	"encoding/json"
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"go.uber.org/zap"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
)

func gatewayConfig() *config.Config {
	return &config.Config{BrowserOrigin: "http://localhost:3000", JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", HTTPMaxBodyBytes: 1024, HTTPRatePerMinute: 120, HTTPRateBurst: 100}
}
func proxyMap(handler http.Handler) map[string]http.Handler {
	return map[string]http.Handler{"auth": handler, "storage": handler, "topology": handler, "provisioner": handler, "executor": handler, "catalog": handler}
}

func TestEveryDocumentedGatewayRouteIsRegistered(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	cfg := gatewayConfig()
	doc, err := api.Document()
	if err != nil {
		t.Fatal(err)
	}
	called := false
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(204) })
	endpoint := newRouter(cfg, proxyMap(upstream))
	token, err := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "u@example.com", "editor", time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			t.Run(method+path, func(t *testing.T) {
				url := strings.ReplaceAll(strings.ReplaceAll(path, "{id}", uuid.NewString()), "{revision}", "1")
				request := httptest.NewRequest(method, url, strings.NewReader("{}"))
				if path == "/api/v1/auth/session" && method != "POST" {
					cookieToken, e := auth.IssueBrowserToken(testSecret, "auth", "helmsman", uuid.NewString(), "u@example.com", "editor", time.Hour, 1, uuid.NewString())
					if e != nil {
						t.Fatal(e)
					}
					request.AddCookie(&http.Cookie{Name: auth.BrowserCookieName(cfg.BrowserOrigin), Value: cookieToken})
					request.Header.Set("Origin", cfg.BrowserOrigin)
					request.Header.Set(auth.CSRFHeader, auth.CSRFToken(cookieToken, testSecret))
				} else {
					request.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				called = false
				endpoint.ServeHTTP(w, request)
				if path == "/health" || path == "/api/v1/openapi.yaml" {
					if w.Code != 200 || called {
						t.Fatalf("local route status=%d", w.Code)
					}
				} else if w.Code != 204 || !called {
					t.Fatalf("documented route missing: %d %s", w.Code, w.Body.String())
				}
			})
		}
	}
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/openapi.yaml", nil))
	if w.Header().Get("Content-Type") != "application/yaml" || w.Body.String() != string(api.Specification) {
		t.Fatal("served specification differs from the contract")
	}
	for _, path := range []string{"/projects", "/auth/login", "/validate", "/api/projects", "/api/v2/catalog"} {
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatalf("unexpected legacy route: %s status=%d", path, w.Code)
		}
		if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProxyPreservesVersionQueryJWTAndCorrelationID(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	received := make(chan *http.Request, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Clone(r.Context())
		w.Header().Set("X-Request-ID", r.Header.Get("X-Request-ID"))
		httpx.WriteError(w, 409, "safe conflict")
	}))
	defer upstream.Close()
	cfg := gatewayConfig()
	endpoint := middleware.Stack(cfg, zap.NewNop(), newRouter(cfg, proxyMap(newProxy(upstream.URL))))
	token, _ := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "u@example.com", "viewer", time.Hour, 1)
	id := uuid.NewString()
	request := httptest.NewRequest("GET", "/api/v1/catalog?format=json", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Request-ID", id)
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, request)
	got := <-received
	if got.URL.Path != "/api/v1/catalog" || got.URL.RawQuery != "format=json" || got.Header.Get("Authorization") != "Bearer "+token || got.Header.Get("X-Request-ID") != id {
		t.Fatal("proxy changed the contract request")
	}
	if w.Code != 409 || w.Header().Get("X-Request-ID") != id {
		t.Fatal("proxy changed the error response")
	}
	var response api.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.RequestID != id || response.Error.Code != api.Conflict {
		t.Fatal("response correlation lost")
	}
}

// The documented access matrix must agree with the actual gateway middleware.
func TestDocumentedSecurityAndRolesMatchGateway(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	doc, err := api.Document()
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			t.Run(method+path, func(t *testing.T) {
				called := false
				upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					called = true
					w.WriteHeader(http.StatusNoContent)
				})
				cfg := gatewayConfig()
				cfg.BrowserOrigin = "http://localhost:3000"
				endpoint := newRouter(cfg, proxyMap(upstream))
				url := strings.ReplaceAll(strings.ReplaceAll(path, "{id}", uuid.NewString()), "{revision}", "1")
				public := operation.Security != nil && len(*operation.Security) == 0
				w := httptest.NewRecorder()
				endpoint.ServeHTTP(w, httptest.NewRequest(method, url, nil))
				if public {
					if w.Code >= 400 {
						t.Fatalf("documented public route requires authentication: %d", w.Code)
					}
					return
				}
				if w.Code != http.StatusUnauthorized || called {
					t.Fatal("protected route accepts an unauthenticated request")
				}
				raw, err := json.Marshal(operation.Extensions["x-roles"])
				if err != nil {
					t.Fatal(err)
				}
				var roles []string
				if err := json.Unmarshal(raw, &roles); err != nil || len(roles) == 0 {
					t.Fatal("protected operation must document its roles")
				}
				for _, role := range []string{auth.RoleViewer, auth.RoleEditor, auth.RoleAdmin} {
					allowed := false
					for _, documented := range roles {
						if documented == role {
							allowed = true
						}
					}
					token, err := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "u@example.com", role, time.Hour, 1)
					if err != nil {
						t.Fatal(err)
					}
					request := httptest.NewRequest(method, url, nil)
					if path == "/api/v1/auth/session" {
						token, err = auth.IssueBrowserToken(testSecret, "auth", "helmsman", uuid.NewString(), "u@example.com", role, time.Hour, 1, uuid.NewString())
						if err != nil {
							t.Fatal(err)
						}
						request.AddCookie(&http.Cookie{Name: auth.BrowserCookieName("http://localhost:3000"), Value: token})
						request.Header.Set("Origin", "http://localhost:3000")
						request.Header.Set(auth.CSRFHeader, auth.CSRFToken(token, testSecret))
					} else {
						request.Header.Set("Authorization", "Bearer "+token)
					}
					w = httptest.NewRecorder()
					called = false
					endpoint.ServeHTTP(w, request)
					if allowed {
						if w.Code != http.StatusNoContent || !called {
							t.Fatalf("%s is documented as allowed but rejected: %d", role, w.Code)
						}
					} else {
						if w.Code != http.StatusForbidden || called {
							t.Fatalf("%s exceeds documented access: %d", role, w.Code)
						}
						if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
							t.Fatal(err)
						}
					}
				}
			})
		}
	}
}
