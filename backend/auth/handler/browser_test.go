package handler

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/repository"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrowserCookieRoundtripCSRFLogoutAndIndependentSessions(t *testing.T) {
	db := testutil.Database(t)
	origin := "http://localhost:3000"
	cfg := &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman", JWTExpiry: time.Hour, BrowserOrigin: origin}
	hash, err := bcrypt.GenerateFromPassword([]byte("browser-fixture-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.NewString()
	if _, err = db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'browser@example.test',$2,'editor')", user, string(hash)); err != nil {
		t.Fatal(err)
	}
	h := NewAuthHandler(repository.NewUserRepository(db), cfg)
	routes := h.Routes(&teams.Store{DB: db})
	server := httptest.NewServer(routes)
	defer server.Close()
	t.Setenv("AUTH_INTERNAL_URL", server.URL)
	send := func(method, path, body string, cookie *http.Cookie, csrf, requestOrigin string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", requestOrigin)
		r.Header.Set(auth.CSRFHeader, csrf)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w
	}
	login := func(previous *http.Cookie) (*http.Cookie, api.BrowserSession) {
		t.Helper()
		w := send("POST", "/api/v1/auth/session", `{"email":"browser@example.test","password":"browser-fixture-password"}`, previous, "login", origin)
		if w.Code != 200 {
			t.Fatalf("browser login %d %s", w.Code, w.Body.String())
		}
		if err := api.ValidateJSON("BrowserSession", w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
		var session api.BrowserSession
		if err := json.Unmarshal(w.Body.Bytes(), &session); err != nil {
			t.Fatal(err)
		}
		c := w.Result().Cookies()[0]
		if !c.HttpOnly || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 || strings.Contains(w.Body.String(), c.Value) {
			t.Fatal("browser credential exposed")
		}
		return c, session
	}
	for _, requestOrigin := range []string{"", "null", "https://evil.example.test"} {
		if w := send("POST", "/api/v1/auth/session", "{}", nil, "login", requestOrigin); w.Code != 403 {
			t.Fatal("login CSRF accepted", w.Code)
		}
	}
	first, identity := login(nil)
	second, _ := login(nil)
	if identity.User.ID != user || identity.CSRFToken == "" {
		t.Fatal("missing public identity")
	}
	if w := send("GET", "/api/v1/auth/session", "", first, "", ""); w.Code != 200 {
		t.Fatal("session restore failed", w.Code)
	}
	for _, csrf := range []string{"", "wrong"} {
		if w := send("POST", "/api/v1/teams", `{"name":"team"}`, first, csrf, origin); w.Code != 403 {
			t.Fatal("write without CSRF accepted", w.Code)
		}
		if w := send("DELETE", "/api/v1/auth/session", "", first, csrf, origin); w.Code != 403 {
			t.Fatal("logout without CSRF accepted", w.Code)
		}
	}
	if w := send("POST", "/api/v1/teams", `{"name":"team"}`, first, identity.CSRFToken, "https://evil.example.test"); w.Code != 403 {
		t.Fatal("foreign write accepted")
	}
	if w := send("POST", "/api/v1/teams", `{"name":"team"}`, first, identity.CSRFToken, origin); w.Code != 201 {
		t.Fatal("valid cookie write rejected", w.Code, w.Body.String())
	}
	rotated, current := login(first)
	if w := send("GET", "/api/v1/auth/session", "", first, "", ""); w.Code != 401 {
		t.Fatal("previous sign-in survived rotation", w.Code)
	}
	w := send("DELETE", "/api/v1/auth/session", "", rotated, current.CSRFToken, origin)
	if w.Code != 204 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout failed", w.Code, w.Body.String())
	}
	if w := send("GET", "/api/v1/auth/session", "", rotated, "", ""); w.Code != 401 {
		t.Fatal("logged-out cookie accepted", w.Code)
	}
	r := httptest.NewRequest("GET", "/api/v1/auth/tokens", nil)
	r.Header.Set("Authorization", "Bearer "+rotated.Value)
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("copied browser JWT survived logout", w.Code)
	}
	if w := send("GET", "/api/v1/auth/session", "", second, "", ""); w.Code != 200 {
		t.Fatal("logout revoked another device", w.Code)
	}
	if _, err = db.Exec("UPDATE users SET role='viewer' WHERE id=$1", user); err != nil {
		t.Fatal(err)
	}
	if w := send("GET", "/api/v1/auth/session", "", second, "", ""); w.Code != 401 {
		t.Fatal("account change did not revoke cookie", w.Code)
	}
	third, last := login(nil)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if w := send("DELETE", "/api/v1/auth/session", "", third, last.CSRFToken, origin); w.Code != 503 || len(w.Result().Cookies()) != 0 {
		t.Fatal("unconfirmed logout cleared the cookie", w.Code)
	}
}
