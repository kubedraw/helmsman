package middleware

import (
	"fmt"
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"go.uber.org/zap"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

const testSecret = "test-only-secret-012345678901234567890123456789"

func TestAuthenticationAndRoles(t *testing.T) {
	authtest.SessionResolver(t, "test-only-secret-012345678901234567890123456789", "auth", "helmsman")
	id := uuid.NewString()
	endpoint := AuthMiddleware(testSecret, "auth", "helmsman")(RequireRoles("editor", "admin")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := GetUserID(r.Context())
		if !ok || got != id {
			t.Error("identity missing")
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	for _, tc := range []struct {
		role, header string
		status       int
	}{
		{"", "", 401}, {"viewer", "Bearer", 403}, {"editor", "Bearer", 204}, {"admin", "bearer", 204},
		{"editor", "Basic", 401}, {"editor", "Bearer extra", 401},
	} {
		// Header is assembled below so malformed authorization also has a valid signed token.
		t.Run(tc.role+tc.header, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/write", nil)
			if tc.role != "" {
				token, err := auth.IssueToken(testSecret, "auth", "helmsman", id, "u@example.com", tc.role, time.Hour, 1)
				if err != nil {
					t.Fatal(err)
				}
				r.Header.Set("Authorization", tc.header+" "+token)
			}
			w := httptest.NewRecorder()
			endpoint.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d", w.Code, tc.status)
			}
		})
	}
}

func TestMalformedBearerReturnsUnauthorized(t *testing.T) {
	endpoint := AuthMiddleware(testSecret, "auth", "helmsman")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("malformed token reached handler") }))
	for _, header := range []string{"Bearer x", "Bearer", "Bearer a.b.c", "Bearer x extra"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("header=%q status=%d", header, w.Code)
		}
	}
}

func TestRateLimitUsesPeerIP(t *testing.T) {
	called := 0
	endpoint := RateLimitMiddleware(60, 2)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called++; w.WriteHeader(204) }))
	for i := 0; i < 3; i++ {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = fmt.Sprintf("192.0.2.1:%d", 1000+i)
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", 10+i))
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if i == 2 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatal("forwarded IP bypassed limiter")
		}
	}
	if called != 2 {
		t.Fatalf("called=%d", called)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.0.2.2:3000"
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal("different peer blocked")
	}
}

func TestRateLimiterBoundAndRefill(t *testing.T) {
	now := time.Now()
	limiter := newRateLimiter(60, 1)
	limiter.now = func() time.Time { return now }
	if ok, _ := limiter.allow("one"); !ok {
		t.Fatal("first rejected")
	}
	if ok, retry := limiter.allow("one"); ok || retry != 1 {
		t.Fatal("burst not enforced")
	}
	now = now.Add(time.Second)
	if ok, _ := limiter.allow("one"); !ok {
		t.Fatal("refill failed")
	}
	for i := 1; i < maxRateClients; i++ {
		limiter.allow(fmt.Sprint(i))
	}
	if ok, _ := limiter.allow("overflow"); ok || len(limiter.clients) != maxRateClients {
		t.Fatal("unbounded client map")
	}
	now = now.Add(11 * time.Minute)
	if ok, _ := limiter.allow("new"); !ok || len(limiter.clients) != 1 {
		t.Fatal("stale buckets not reclaimed")
	}
}

func TestRateLimiterConcurrent(t *testing.T) {
	limiter := newRateLimiter(60, 100)
	var group sync.WaitGroup
	for i := 0; i < 50; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := 0; j < 10; j++ {
				limiter.allow("same")
			}
		}()
	}
	group.Wait()
	if len(limiter.clients) != 1 {
		t.Fatal("unexpected buckets")
	}
}

func TestBodyLimitsAndStrictJSON(t *testing.T) {
	endpoint := BodyLimitMiddleware(40)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if httpx.DecodeJSON(w, r, &body) {
			w.WriteHeader(204)
		}
	}))
	for _, tc := range []struct {
		name, body string
		chunked    bool
		status     int
	}{
		{"valid", `{"name":"a"}`, false, 204},
		{"unknown field", `{"name":"a","role":"admin"}`, false, 400},
		{"trailing object", `{"name":"a"}{}`, false, 400},
		{"malformed", `{"name":`, false, 400},
		{"large length", `{"name":"` + strings.Repeat("x", 60) + `"}`, false, 413},
		{"large chunked", `{"name":"` + strings.Repeat("x", 60) + `"}`, true, 413},
		{"large trailing whitespace", `{"name":"a"}` + strings.Repeat(" ", 60), true, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			if tc.chunked {
				r.ContentLength = -1
			}
			w := httptest.NewRecorder()
			endpoint.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.status, w.Body.String())
			}
		})
	}
}

func TestAuthSpecificLimitAndRequestID(t *testing.T) {
	cfg := &config.Config{HTTPMaxBodyBytes: 1024, HTTPRatePerMinute: 120, HTTPRateBurst: 30}
	endpoint := Stack(cfg, zap.NewNop(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Request-ID") == "" || r.Header.Get("X-Request-ID") != w.Header().Get("X-Request-ID") {
			t.Error("request ID not forwarded")
		}
		w.WriteHeader(204)
	}))
	for i := 0; i < 6; i++ {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = "192.0.2.1:3000"
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if i == 5 && w.Code != 429 {
			t.Fatal("auth burst not enforced")
		}
	}
	r := httptest.NewRequest("GET", "/api/v1/projects", nil)
	r.RemoteAddr = "192.0.2.1:3000"
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal("auth-specific limit blocked other routes")
	}
}

func TestLoginBurstDoesNotBlockCredentialManagement(t *testing.T) {
	cfg := &config.Config{HTTPMaxBodyBytes: 1024, HTTPRatePerMinute: 120, HTTPRateBurst: 30}
	endpoint := Stack(cfg, zap.NewNop(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	send := func(method, path string) int {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "192.0.2.2:3000"
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		return w.Code
	}
	for range 5 {
		if send("POST", "/api/v1/auth/login") != 204 {
			t.Fatal("initial login blocked")
		}
	}
	if send("POST", "/api/v1/auth/session") != 429 {
		t.Fatal("browser login bypassed brute-force limiter")
	}
	if send("POST", "/api/v1/auth/register") != 429 {
		t.Fatal("password endpoints do not share brute-force limit")
	}
	for _, request := range []struct{ method, path string }{
		{"GET", "/api/v1/auth/providers"}, {"GET", "/api/v1/auth/tokens"}, {"POST", "/api/v1/auth/tokens"},
		{"DELETE", "/api/v1/auth/tokens/id"}, {"POST", "/internal/api-tokens/resolve"}, {"POST", "/internal/sessions/verify"},
	} {
		if got := send(request.method, request.path); got != 204 {
			t.Fatalf("%s %s blocked by login attempts: %d", request.method, request.path, got)
		}
	}
	for _, path := range []string{"/api/v1/auth/oidc/login", "/api/v1/auth/oidc/callback"} {
		if send("GET", path) != 429 {
			t.Fatal("SSO endpoint bypassed brute-force limiter")
		}
	}
}

func TestCredentialTrafficHasASeparateBoundedRateBudget(t *testing.T) {
	cfg := &config.Config{HTTPMaxBodyBytes: 4096, HTTPRatePerMinute: 1, HTTPRateBurst: 2}
	endpoint := Stack(cfg, zap.NewNop(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	send := func(path string) int {
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = "192.0.2.30:3000"
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		return w.Code
	}
	for range 8 {
		if code := send("/internal/sessions/verify"); code != 204 {
			t.Fatalf("service request rejected: %d", code)
		}
	}
	if send("/internal/api-tokens/resolve") != 429 {
		t.Fatal("service traffic is unbounded")
	}
	for range 2 {
		if send("/api/v1/auth/login") != 204 {
			t.Fatal("service traffic consumed public budget")
		}
	}
	if send("/api/v1/auth/login") != 429 {
		t.Fatal("public rate limit disabled")
	}
}
