package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBrowserOriginAndCookieSecurity(t *testing.T) {
	for _, tc := range []struct {
		raw, env string
		valid    bool
	}{
		{"", "development", true}, {"https://app.example.test", "production", true},
		{"http://localhost:3000", "development", true}, {"http://app.example.test", "development", false},
		{"http://localhost:3000", "production", false}, {"", "production", false},
		{"https://user:password@app.example.test", "production", false}, {"https://app.example.test/path", "production", false},
		{"https://app.example.test?query=1", "production", false}, {"https://app.example.test#hash", "production", false},
	} {
		_, err := NormalizeBrowserOrigin(tc.raw, tc.env)
		if (err == nil) != tc.valid {
			t.Errorf("origin validation: %q %v", tc.raw, err)
		}
	}
	normalized, err := NormalizeBrowserOrigin("HTTPS://APP.EXAMPLE.TEST:443/", "production")
	if err != nil || normalized != "https://app.example.test" {
		t.Fatal("origin not canonical", normalized, err)
	}
	origin := normalized
	w := httptest.NewRecorder()
	SetBrowserCookie(w, origin, "opaque", time.Now().Add(time.Hour))
	c := w.Result().Cookies()[0]
	if c.Name != "__Host-helmsman_session" || !c.HttpOnly || !c.Secure || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode {
		t.Fatal("unsafe session cookie")
	}
	w = httptest.NewRecorder()
	ClearBrowserCookie(w, origin)
	if w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("cookie not cleared")
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Origin", origin)
	r.Header.Set(CSRFHeader, CSRFToken("session", testSecret))
	if !ValidCSRF(r, origin, "session", testSecret) || ValidCSRF(r, origin, "another", testSecret) {
		t.Fatal("CSRF is not bound to the session")
	}
	for _, bad := range []string{"", "null", "https://evil.example.test"} {
		r.Header.Set("Origin", bad)
		if ValidCSRF(r, origin, "session", testSecret) {
			t.Fatal("foreign origin accepted")
		}
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: BrowserCookieName(origin), Value: "a"})
	r.AddCookie(&http.Cookie{Name: BrowserCookieName(origin), Value: "b"})
	if _, err := BrowserCookie(r, origin); err == nil {
		t.Fatal("ambiguous cookies accepted")
	}
}
