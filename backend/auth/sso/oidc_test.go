package sso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestURLPolicy(t *testing.T) {
	for _, s := range []string{"http://example.com", "https://user:password@example.com", "file:///tmp/key", "https://example.com?redirect=x"} {
		if _, e := allowedURL(s, true); e == nil {
			t.Fatal(s)
		}
	}
	if _, e := allowedURL("http://127.0.0.1:8000/api/v1/auth/oidc/callback", true); e != nil {
		t.Fatal(e)
	}
	if _, e := allowedURL("http://127.0.0.1", false); e == nil {
		t.Fatal("production HTTP accepted")
	}
}
func TestOIDCCallbackVerificationAndReplay(t *testing.T) {
	db := testutil.Database(t)
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	var issuer, nonce, challenge, variant string
	exchanges := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"}}); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}}); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		exchanges++
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if hash(r.Form.Get("code_verifier")) != challenge {
			t.Error("PKCE verifier mismatch")
			http.Error(w, "PKCE", 400)
			return
		}
		now := time.Now().Unix()
		claims := jwt.MapClaims{"iss": issuer, "sub": "subject-" + variant, "aud": "helmsman-test", "exp": now + 300, "iat": now, "nonce": nonce, "email": "oidc-" + variant + "@example.test", "email_verified": true}
		switch variant {
		case "issuer":
			claims["iss"] = "https://foreign.example"
		case "audience":
			claims["aud"] = "foreign"
		case "nonce":
			claims["nonce"] = "foreign"
		case "email":
			claims["email_verified"] = false
		case "expiry":
			claims["exp"] = now - 300
		case "azp":
			claims["azp"] = "foreign"
		}
		signKey := key
		if variant == "signature" {
			signKey, _ = rsa.GenerateKey(rand.Reader, 2048)
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "test"
		raw, _ := token.SignedString(signKey)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"access_token": "provider-private", "token_type": "Bearer", "expires_in": 300, "id_token": raw}); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	issuer = server.URL
	h, e := New(context.Background(), db, &config.Config{Env: "development", JWTSecret: strings.Repeat("s", 40), JWTIssuer: "helmsman-auth", JWTAudience: "helmsman", JWTExpiry: time.Hour, OIDCIssuer: issuer, OIDCClientID: "helmsman-test", OIDCCallbackURL: "http://localhost:3000/api/v1/auth/oidc/callback", OIDCFrontendURL: "http://localhost:3000", OIDCAllowLoopbackHTTP: true})
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{"valid", "issuer", "audience", "nonce", "email", "expiry", "azp", "signature", "cookie"} {
		t.Run(v, func(t *testing.T) {
			variant = v
			login := httptest.NewRecorder()
			h.Login(login, httptest.NewRequest("GET", "/api/v1/auth/oidc/login", nil))
			if login.Code != 302 {
				t.Fatalf("login %d %s", login.Code, login.Body.String())
			}
			location, _ := url.Parse(login.Header().Get("Location"))
			nonce = location.Query().Get("nonce")
			challenge = location.Query().Get("code_challenge")
			state := location.Query().Get("state")
			cookie := login.Result().Cookies()[0]
			if nonce == "" || challenge == "" || location.Query().Get("code_challenge_method") != "S256" || !cookie.HttpOnly {
				t.Fatal("unsafe authorization request")
			}
			request := func() *http.Request {
				r := httptest.NewRequest("GET", "/api/v1/auth/oidc/callback?state="+url.QueryEscape(state)+"&code=code", nil)
				if v == "cookie" {
					r.AddCookie(&http.Cookie{Name: cookie.Name, Value: "foreign"})
				} else {
					r.AddCookie(cookie)
				}
				return r
			}
			callback := httptest.NewRecorder()
			h.CallbackHandler(callback, request())
			want := 401
			if v == "valid" {
				want = 302
			}
			if callback.Code != want {
				t.Fatalf("callback %d body %s", callback.Code, callback.Body.String())
			}
			if v == "valid" {
				if !strings.HasPrefix(callback.Header().Get("Location"), h.Frontend+"/auth/complete#token=") {
					t.Fatal("unsafe redirect")
				}
				target, parseErr := url.Parse(callback.Header().Get("Location"))
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				raw, parseErr := url.QueryUnescape(strings.TrimPrefix(target.Fragment, "token="))
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				session, parseErr := auth.ParseToken(raw, h.Config.JWTSecret, h.Config.JWTIssuer, h.Config.JWTAudience)
				if parseErr != nil || session.SessionVersion != 1 {
					t.Fatalf("OIDC issued an invalid session: %v", parseErr)
				}
				before := exchanges
				again := httptest.NewRecorder()
				h.CallbackHandler(again, request())
				if again.Code != 401 || exchanges != before {
					t.Fatal("callback replay accepted")
				}
			}
		})
	}
}
func TestIdentityMappingDoesNotLinkLocalEmail(t *testing.T) {
	db := testutil.Database(t)
	h := &Handler{DB: db, Issuer: "https://issuer.example"}
	ctx := context.Background()
	local := uuid.NewString()
	if _, e := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'local@example.test','hash','admin')", local); e != nil {
		t.Fatal(e)
	}
	if _, _, _, _, e := h.Identity(ctx, "foreign", "local@example.test"); e != ErrEmailCollision {
		t.Fatal(e)
	}
	id, email, role, _, e := h.Identity(ctx, "sso-subject", "sso@example.test")
	if e != nil || role != "viewer" {
		t.Fatal(e, role)
	}
	if _, e := db.Exec("UPDATE users SET role='editor' WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	id2, email2, role2, version2, e := h.Identity(ctx, "sso-subject", "changed@example.test")
	if e != nil || id != id2 || email != email2 || role2 != "editor" || version2 != 2 {
		t.Fatal("mapping changed", e)
	}
}

func TestCallbackMustShareFrontendOrigin(t *testing.T) {
	if _, e := New(context.Background(), nil, &config.Config{Env: "development", OIDCIssuer: "http://localhost:8088/realms/helmsman", OIDCClientID: "helmsman", OIDCCallbackURL: "http://127.0.0.1:8000/api/v1/auth/oidc/callback", OIDCFrontendURL: "http://localhost:3000", OIDCAllowLoopbackHTTP: true}); e == nil {
		t.Fatal("cross-origin callback would lose its state cookie")
	}
}
