package sso

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/sessions"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"golang.org/x/oauth2"
)

type Handler struct {
	DB                         *sql.DB
	Config                     *config.Config
	Issuer, Callback, Frontend string
	OAuth                      oauth2.Config
	Verifier                   *oidc.IDTokenVerifier
	Client                     *http.Client
}

func allowedURL(raw string, development bool) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid OIDC URL")
	}
	loopback := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	allowed := u.Scheme == "https" || (development && u.Scheme == "http" && loopback)
	if !allowed {
		return nil, errors.New("OIDC URLs require HTTPS (development allows loopback HTTP only)")
	}
	return u, nil
}
func New(ctx context.Context, db *sql.DB, cfg *config.Config) (*Handler, error) {
	issuer := cfg.OIDCIssuer
	if issuer == "" {
		return nil, nil
	}
	dev := cfg.Env == "development" && cfg.OIDCAllowLoopbackHTTP
	callback, frontend := cfg.OIDCCallbackURL, cfg.OIDCFrontendURL
	for _, raw := range []string{issuer, callback, frontend} {
		if _, e := allowedURL(raw, dev); e != nil {
			return nil, e
		}
	}
	callbackURL, _ := url.Parse(callback)
	frontendURL, _ := url.Parse(frontend)
	if callbackURL.Path != "/api/v1/auth/oidc/callback" || (frontendURL.Path != "" && frontendURL.Path != "/") || callbackURL.Scheme != frontendURL.Scheme || callbackURL.Host != frontendURL.Host {
		return nil, errors.New("OIDC callback must use the frontend origin and /api/v1/auth/oidc/callback")
	}
	browserOrigin, originErr := auth.NormalizeBrowserOrigin(cfg.BrowserOrigin, cfg.Env)
	if originErr != nil || browserOrigin != strings.TrimRight(frontend, "/") {
		return nil, errors.New("OIDC_FRONTEND_URL must match BROWSER_ORIGIN")
	}
	cfg.BrowserOrigin = browserOrigin
	clientID := cfg.OIDCClientID
	if clientID == "" {
		return nil, errors.New("OIDC_CLIENT_ID is required")
	}
	secret := cfg.OIDCClientSecret
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return errors.New("too many redirects")
		}
		_, e := allowedURL(req.URL.Scheme+"://"+req.URL.Host+req.URL.Path, dev)
		return e
	}}
	client.Transport = LimitBody(http.DefaultTransport)
	discovery := oidc.ClientContext(ctx, client)
	provider, e := oidc.NewProvider(discovery, issuer)
	if e != nil {
		// Provider errors may contain their HTTP response body, redirects or URLs.
		// This error reaches the startup logger; retain only the safe stage name.
		return nil, errors.New("OIDC discovery failed")
	}
	var metadata struct {
		JWKS string `json:"jwks_uri"`
	}
	if e = provider.Claims(&metadata); e != nil {
		return nil, errors.New("OIDC discovery metadata is invalid")
	}
	if _, e = allowedURL(metadata.JWKS, dev); e != nil {
		return nil, e
	}
	ep := provider.Endpoint()
	for _, raw := range []string{ep.AuthURL, ep.TokenURL} {
		if _, e = allowedURL(raw, dev); e != nil {
			return nil, e
		}
	}
	return &Handler{DB: db, Config: cfg, Issuer: issuer, Callback: callback, Frontend: strings.TrimRight(frontend, "/"), Client: client,
		OAuth:    oauth2.Config{ClientID: clientID, ClientSecret: secret, Endpoint: ep, RedirectURL: callback, Scopes: []string{oidc.ScopeOpenID, "profile", "email"}},
		Verifier: provider.VerifierContext(oidc.ClientContext(context.Background(), client), &oidc.Config{ClientID: clientID, SupportedSigningAlgs: []string{"RS256", "ES256", "PS256"}})}, nil
}
func random() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func hash(s string) string {
	v := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(v[:])
}
func (h *Handler) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "helmsman_oidc_state", Value: value, Path: "/api/v1/auth/oidc", HttpOnly: true, Secure: strings.HasPrefix(h.Callback, "https:"), SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	state, nonce, verifier := random(), random(), oauth2.GenerateVerifier()
	tx, e := h.DB.BeginTx(r.Context(), nil)
	if e != nil {
		httpx.WriteError(w, 503, "authentication unavailable")
		return
	}
	defer cleanup.Rollback(tx)
	_, e = tx.ExecContext(r.Context(), "DELETE FROM oidc_states WHERE expires_at<now()")
	if e == nil {
		_, e = tx.ExecContext(r.Context(), "INSERT INTO oidc_states(state_hash,nonce,verifier,expires_at) VALUES($1,$2,$3,now()+interval '5 minutes')", hash(state), nonce, verifier)
	}
	if e != nil || tx.Commit() != nil {
		httpx.WriteError(w, 503, "authentication unavailable")
		return
	}
	h.cookie(w, state, 300)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, h.OAuth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}
func (h *Handler) CallbackHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	c, e := r.Cookie("helmsman_oidc_state")
	h.cookie(w, "", -1)
	if e != nil || len(state) != 43 || subtle.ConstantTimeCompare([]byte(state), []byte(c.Value)) != 1 || code == "" || len(code) > 4096 {
		httpx.WriteError(w, 401, "invalid OIDC callback")
		return
	}
	var nonce, verifier string
	e = h.DB.QueryRowContext(r.Context(), "DELETE FROM oidc_states WHERE state_hash=$1 AND expires_at>now() RETURNING nonce,verifier", hash(state)).Scan(&nonce, &verifier)
	if e != nil {
		httpx.WriteError(w, 401, "expired or replayed login")
		return
	}
	ctx := oidc.ClientContext(r.Context(), h.Client)
	tok, e := h.OAuth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if e != nil {
		httpx.WriteError(w, 401, "OIDC exchange failed")
		return
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		httpx.WriteError(w, 401, "missing identity token")
		return
	}
	id, e := h.Verifier.Verify(ctx, raw)
	if e != nil || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(nonce)) != 1 {
		httpx.WriteError(w, 401, "invalid identity token")
		return
	}
	var claims struct {
		Email           string `json:"email"`
		Verified        bool   `json:"email_verified"`
		AuthorizedParty string `json:"azp"`
	}
	if e = id.Claims(&claims); e != nil || !claims.Verified || len(id.Subject) == 0 || len(id.Subject) > 255 || len(claims.Email) > 254 || !strings.Contains(claims.Email, "@") || (len(id.Audience) > 1 && claims.AuthorizedParty != h.OAuth.ClientID) || (claims.AuthorizedParty != "" && claims.AuthorizedParty != h.OAuth.ClientID) {
		httpx.WriteError(w, 401, "unverified identity")
		return
	}
	uid, email, role, version, e := h.Identity(ctx, id.Subject, claims.Email)
	if errors.Is(e, ErrEmailCollision) {
		httpx.WriteError(w, 409, "email belongs to another account; administrator must resolve identities")
		return
	}
	if e != nil {
		httpx.WriteError(w, 503, "authentication unavailable")
		return
	}
	previous, _ := auth.BrowserCookie(r, h.Config.BrowserOrigin)
	store := &sessions.Store{DB: h.DB}
	token, session, e := store.Start(r.Context(), h.Config, uid, email, role, version, previous)
	if e != nil {
		httpx.WriteError(w, 503, "authentication unavailable")
		return
	}
	auth.SetBrowserCookie(w, h.Config.BrowserOrigin, token, session.ExpiresAt.Time)
	http.Redirect(w, r, h.Frontend+"/auth/complete", http.StatusFound)
}

var ErrEmailCollision = errors.New("identity email collision")

func (h *Handler) Identity(ctx context.Context, subject, email string) (string, string, string, int64, error) {
	tx, e := h.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", "", "", 0, e
	}
	defer cleanup.Rollback(tx)
	_, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", h.Issuer+"\n"+subject)
	if e != nil {
		return "", "", "", 0, e
	}
	var uid, storedEmail, role string
	var version int64
	e = tx.QueryRowContext(ctx, "SELECT u.id,u.email,u.role,u.session_version FROM oidc_identities i JOIN users u ON u.id=i.user_id WHERE issuer=$1 AND subject=$2", h.Issuer, subject).Scan(&uid, &storedEmail, &role, &version)
	if e == nil {
		e = tx.Commit()
		return uid, storedEmail, role, version, e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return "", "", "", 0, e
	}
	uid = uuid.NewString()
	res, e := tx.ExecContext(ctx, "INSERT INTO users(id,email,password,role) VALUES($1,$2,'!oidc-only','viewer') ON CONFLICT(email) DO NOTHING", uid, email)
	if e != nil {
		return "", "", "", 0, e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return "", "", "", 0, e
	}
	if n == 0 {
		return "", "", "", 0, ErrEmailCollision
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO oidc_identities(issuer,subject,user_id) VALUES($1,$2,$3)", h.Issuer, subject, uid)
	if e != nil {
		return "", "", "", 0, e
	}
	return uid, email, "viewer", 1, tx.Commit()
}
func Routes(mux *httpx.Router, h *Handler) {
	mux.HandleFunc("GET /api/v1/auth/providers", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, 200, map[string]bool{"oidc": h != nil})
	})
	if h != nil {
		mux.HandleFunc("GET /api/v1/auth/oidc/login", h.Login)
		mux.HandleFunc("GET /api/v1/auth/oidc/callback", h.CallbackHandler)
	}
}

// Bound provider responses even when a faulty provider streams an endless body.
func LimitBody(next http.RoundTripper) http.RoundTripper {
	return roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		resp, e := next.RoundTrip(r)
		if e == nil {
			resp.Body = &limitedBody{Reader: io.LimitReader(resp.Body, 1<<20), closer: resp.Body}
		}
		return resp, e
	})
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type limitedBody struct {
	io.Reader
	closer io.Closer
}

func (b *limitedBody) Close() error { return b.closer.Close() }
