package handler

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kubedraw/helmsman/backend/auth/repository"
	"github.com/kubedraw/helmsman/backend/auth/sso"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
)

// This opt-in test uses an actual disposable Keycloak, never a fake token endpoint.
// Its HTTP form driver verifies the protocol; it does not replace browser UI tests.
func TestKeycloakAuthorizationCodeAcrossAuthReplicas(t *testing.T) {
	var settings struct {
		Issuer       string `env:"HELMSMAN_TEST_OIDC_ISSUER"`
		ClientSecret string `env:"HELMSMAN_TEST_OIDC_CLIENT_SECRET"`
		Username     string `env:"HELMSMAN_TEST_OIDC_USERNAME"`
		Password     string `env:"HELMSMAN_TEST_OIDC_PASSWORD"`
	}
	if err := envconfig.Read(&settings); err != nil {
		t.Fatal(err)
	}
	if settings.Issuer == "" {
		t.Skip("disposable Keycloak environment required")
	}
	if settings.Issuer != "http://127.0.0.1:8080/realms/helmsman-test" || settings.ClientSecret == "" || settings.Username == "" || settings.Password == "" {
		t.Fatal("unexpected or incomplete disposable identity-provider configuration")
	}
	db := testutil.Database(t)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	discovery := settings.Issuer + "/.well-known/openid-configuration"
	deadline := time.Now().Add(3 * time.Minute)
	for {
		response, err := client.Get(discovery)
		ready := false
		if err == nil {
			ready = response.StatusCode == 200
			cleanup.Close(response.Body)
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("disposable Keycloak discovery did not become ready")
		}
		time.Sleep(time.Second)
	}
	const origin = "http://127.0.0.1:18981"
	cfg := &config.Config{Env: "development", JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman",
		JWTExpiry: time.Hour, BrowserOrigin: origin, OIDCIssuer: settings.Issuer, OIDCClientID: "helmsman-test",
		OIDCClientSecret: settings.ClientSecret, OIDCCallbackURL: origin + "/api/v1/auth/oidc/callback",
		OIDCFrontendURL: origin, OIDCAllowLoopbackHTTP: true}
	replicas := make([]http.Handler, 2)
	for i := range replicas {
		h := NewAuthHandler(repository.NewUserRepository(db), cfg)
		var err error
		h.SSO, err = sso.New(context.Background(), db, cfg)
		if err != nil {
			t.Fatal("real OIDC discovery or verifier setup failed")
		}
		replicas[i] = h.Routes(&teams.Store{DB: db})
	}
	var replica atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replicas[replica.Load()].ServeHTTP(w, r)
	}))
	listener, err := net.Listen("tcp", "127.0.0.1:18981")
	if err != nil {
		t.Fatal("isolated callback listener unavailable")
	}
	cleanup.Close(server.Listener)
	server.Listener = listener
	server.Start()
	defer server.Close()
	t.Setenv("AUTH_INTERNAL_URL", origin)
	send := func(method, target string, body io.Reader, cookie *http.Cookie, csrf string) *http.Response {
		t.Helper()
		req, e := http.NewRequest(method, target, body)
		if e != nil {
			t.Fatal("test request construction failed")
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set(auth.CSRFHeader, csrf)
		}
		response, e := client.Do(req)
		if e != nil {
			t.Fatal("identity-provider HTTP exchange failed")
		}
		return response
	}
	response := send("GET", origin+"/api/v1/auth/oidc/login", nil, nil, "")
	authorization, err := response.Location()
	cleanup.Close(response.Body)
	if err != nil || response.StatusCode != 302 {
		t.Fatal("OIDC login did not redirect")
	}
	query := authorization.Query()
	if query.Get("code_challenge_method") != "S256" || query.Get("code_challenge") == "" || query.Get("nonce") == "" || query.Get("state") == "" {
		t.Fatal("PKCE, nonce or state missing from authorization request")
	}
	callbackBase, _ := url.Parse(cfg.OIDCCallbackURL)
	nonceCookies := jar.Cookies(callbackBase)
	if len(nonceCookies) != 1 {
		t.Fatal("login correlation cookie missing")
	}
	oldNonce := *nonceCookies[0]
	response = send("GET", authorization.String(), nil, nil, "")
	page, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	cleanup.Close(response.Body)
	if err != nil || response.StatusCode != 200 {
		t.Fatal("Keycloak login form unavailable")
	}
	var action string
	for _, form := range regexp.MustCompile(`(?is)<form\b[^>]*>`).FindAllString(string(page), -1) {
		if regexp.MustCompile(`\bid=["']kc-form-login["']`).MatchString(form) {
			match := regexp.MustCompile(`\baction=["']([^"']+)["']`).FindStringSubmatch(form)
			if len(match) == 2 {
				action = html.UnescapeString(match[1])
			}
		}
	}
	formURL, err := url.Parse(action)
	if err != nil || formURL.Scheme != "http" || formURL.Host != "127.0.0.1:8080" || action == "" {
		t.Fatal("unexpected Keycloak login form destination")
	}
	response = send("POST", action, strings.NewReader(url.Values{"username": {settings.Username}, "password": {settings.Password}}.Encode()), nil, "")
	var callback *url.URL
	for redirects := 0; redirects < 12; redirects++ {
		next, e := response.Location()
		cleanup.Close(response.Body)
		if e != nil || response.StatusCode != 302 {
			t.Fatal("Keycloak authorization did not issue a code")
		}
		if next.Scheme == callbackBase.Scheme && next.Host == callbackBase.Host && next.Path == callbackBase.Path {
			callback = next
			break
		}
		if next.Scheme != "http" || next.Host != "127.0.0.1:8080" {
			t.Fatal("unexpected authorization redirect origin")
		}
		response = send("GET", next.String(), nil, nil, "")
	}
	if callback == nil || callback.Query().Get("code") == "" || callback.Query().Get("state") != query.Get("state") {
		t.Fatal("authorization response missing or uncorrelated")
	}
	// A second process must consume the state persisted by the first process.
	replica.Store(1)
	// A mismatched browser correlation cookie must not consume the legitimate state.
	noJar := *client
	noJar.Jar = nil
	invalidReq, _ := http.NewRequest("GET", callback.String(), nil)
	invalidReq.AddCookie(&http.Cookie{Name: oldNonce.Name, Value: strings.Repeat("x", 43)})
	invalid, e := noJar.Do(invalidReq)
	if e != nil {
		t.Fatal("correlation rejection request failed")
	}
	cleanup.Close(invalid.Body)
	if invalid.StatusCode != 401 {
		t.Fatal("mismatched browser correlation accepted")
	}
	response = send("GET", callback.String(), nil, nil, "")
	complete, e := response.Location()
	cookies := response.Cookies()
	cleanup.Close(response.Body)
	if e != nil || response.StatusCode != 302 || complete.String() != origin+"/auth/complete" {
		t.Fatal("real PKCE exchange, ID-token verification or session creation failed")
	}
	var sessionCookie *http.Cookie
	for _, cookie := range cookies {
		if cookie.Path == "/" && cookie.MaxAge > 0 {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Domain != "" {
		t.Fatal("browser session cookie protection missing")
	}
	response = send("GET", origin+"/api/v1/auth/session", nil, nil, "")
	public, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	cleanup.Close(response.Body)
	var session api.BrowserSession
	if err != nil || response.StatusCode != 200 || json.Unmarshal(public, &session) != nil || session.User.Email != "keycloak-user@example.test" || session.User.Role != api.Role("viewer") || session.CSRFToken == "" || strings.Contains(string(public), sessionCookie.Value) {
		t.Fatal("verified OIDC identity did not restore a private least-privilege browser session")
	}
	// Replay the exact code/state with the original nonce cookie, independently of the jar.
	replayReq, _ := http.NewRequest("GET", callback.String(), nil)
	replayReq.AddCookie(&oldNonce)
	replay, e := noJar.Do(replayReq)
	if e != nil {
		t.Fatal("callback replay request failed")
	}
	cleanup.Close(replay.Body)
	if replay.StatusCode != 401 {
		t.Fatal("OIDC authorization callback was reusable")
	}
	for _, cookie := range replay.Cookies() {
		if cookie.Path == "/" && cookie.MaxAge > 0 {
			t.Fatal("replay created another browser session")
		}
	}
	response = send("DELETE", origin+"/api/v1/auth/session", nil, nil, session.CSRFToken)
	cleanup.Close(response.Body)
	if response.StatusCode != 204 {
		t.Fatal("OIDC browser logout failed")
	}
	revokedReq, _ := http.NewRequest("GET", origin+"/api/v1/auth/session", nil)
	revokedReq.AddCookie(sessionCookie)
	revoked, e := noJar.Do(revokedReq)
	if e != nil {
		t.Fatal("revocation verification request failed")
	}
	cleanup.Close(revoked.Body)
	if revoked.StatusCode != 401 {
		t.Fatal("copied OIDC browser cookie survived server logout")
	}
	t.Log("real Keycloak PKCE, cross-replica callback, correlation rejection, one-time state, private session and logout verified")
}
