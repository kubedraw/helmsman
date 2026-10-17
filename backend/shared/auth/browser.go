package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const CSRFHeader = "X-Helmsman-CSRF"

func NormalizeBrowserOrigin(raw, environment string) (string, error) {
	if raw == "" && environment != "production" {
		raw = "http://localhost:3000"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("BROWSER_ORIGIN must be an absolute origin")
	}
	loopback := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	allowed := u.Scheme == "https" || (environment != "production" && u.Scheme == "http" && loopback)
	if !allowed {
		return "", errors.New("BROWSER_ORIGIN requires HTTPS (development allows loopback HTTP)")
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80" {
		host = strings.ToLower(u.Hostname())
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	return u.Scheme + "://" + host, nil
}
func BrowserCookieName(origin string) string {
	if strings.HasPrefix(strings.ToLower(origin), "https://") {
		return "__Host-helmsman_session"
	}
	return "helmsman_session"
}
func BrowserCookie(r *http.Request, origin string) (string, error) {
	var raw string
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == BrowserCookieName(origin) {
			raw = c.Value
			count++
		}
	}
	if count != 1 || raw == "" {
		return "", http.ErrNoCookie
	}
	return raw, nil
}
func SetBrowserCookie(w http.ResponseWriter, origin, raw string, expiry time.Time) {
	age := int(time.Until(expiry).Seconds())
	if age < 1 {
		age = 1
	}
	http.SetCookie(w, &http.Cookie{Name: BrowserCookieName(origin), Value: raw, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(strings.ToLower(origin), "https://"), SameSite: http.SameSiteLaxMode, Expires: expiry, MaxAge: age})
}
func ClearBrowserCookie(w http.ResponseWriter, origin string) {
	http.SetCookie(w, &http.Cookie{Name: BrowserCookieName(origin), Path: "/", HttpOnly: true, Secure: strings.HasPrefix(strings.ToLower(origin), "https://"), SameSite: http.SameSiteLaxMode, Expires: time.Unix(1, 0), MaxAge: -1})
}
func CSRFToken(raw, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("helmsman-browser-csrf\x00" + raw))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func BrowserOriginAllowed(r *http.Request, origin string) bool {
	return origin != "" && r.Header.Get("Origin") == origin && r.Header.Get("Sec-Fetch-Site") != "cross-site"
}
func ValidCSRF(r *http.Request, origin, raw, secret string) bool {
	return BrowserOriginAllowed(r, origin) && hmac.Equal([]byte(r.Header.Get(CSRFHeader)), []byte(CSRFToken(raw, secret)))
}
