package middleware

import (
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrowserWritesRequireOriginAndSessionBoundCSRF(t *testing.T) {
	authtest.SessionResolver(t, testSecret, "auth", "helmsman")
	origin := "http://localhost:3000"
	raw, err := auth.IssueBrowserToken(testSecret, "auth", "helmsman", uuid.NewString(), "browser@example.test", "editor", time.Hour, 1, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	endpoint := AuthMiddleware(testSecret, "auth", "helmsman", origin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		method, requestOrigin, csrf string
		want                        int
	}{
		{"GET", "", "", 204}, {"POST", "", "", 403}, {"POST", origin, "wrong", 403},
		{"POST", "https://evil.test", auth.CSRFToken(raw, testSecret), 403},
		{"POST", origin, auth.CSRFToken(raw, testSecret), 204}, {"DELETE", origin, auth.CSRFToken("other", testSecret), 403},
	} {
		r := httptest.NewRequest(tc.method, "/api/v1/projects", nil)
		r.AddCookie(&http.Cookie{Name: auth.BrowserCookieName(origin), Value: raw})
		r.Header.Set("Origin", tc.requestOrigin)
		r.Header.Set(auth.CSRFHeader, tc.csrf)
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s got %d want %d", tc.method, w.Code, tc.want)
		}
	}
	legacy, e := auth.IssueToken(testSecret, "auth", "helmsman", uuid.NewString(), "legacy@example.test", "editor", time.Hour, 1)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{legacy, "hm_" + uuid.NewString() + "_" + strings.Repeat("a", 43), "malformed"} {
		r := httptest.NewRequest("GET", "/api/v1/projects", nil)
		r.AddCookie(&http.Cookie{Name: auth.BrowserCookieName(origin), Value: bad})
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal("non-browser cookie accepted", w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/api/v1/projects", nil)
	r.Header.Set("Authorization", "Bearer "+raw)
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal("explicit bearer incorrectly requires cookie CSRF", w.Code)
	}
}
