package handler

import (
	"github.com/kubedraw/helmsman/backend/auth/sessions"
	"github.com/kubedraw/helmsman/backend/auth/sso"
	"github.com/kubedraw/helmsman/backend/auth/tokens"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"net/http"

	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

func (h *AuthHandler) Routes(stores ...*teams.Store) http.Handler {
	mux := httpx.NewRouter()
	sso.Routes(mux, h.SSO)
	mux.HandleFunc("GET /health", httpx.HealthHandler("auth"))
	mux.HandleFunc("POST /api/v1/auth/register", h.Register)
	mux.HandleFunc("POST /api/v1/auth/login", h.Login)
	if len(stores) > 0 {
		browser := *h
		browser.Sessions = &sessions.Store{DB: stores[0].DB}
		t := &TeamHandler{Store: stores[0]}
		tokens := &TokenHandler{Store: &tokens.Store{DB: stores[0].DB}, Config: h.cfg}
		protect := middleware.AuthMiddleware(h.cfg.JWTSecret, h.cfg.JWTIssuer, h.cfg.JWTAudience, h.cfg.BrowserOrigin)
		mux.HandleFunc("POST /internal/api-tokens/resolve", tokens.Resolve)
		sessions := &SessionHandler{DB: stores[0].DB, Config: h.cfg}
		mux.HandleFunc("POST /internal/sessions/verify", sessions.Verify)
		mux.HandleFunc("POST /api/v1/auth/session", browser.BrowserLogin)
		mux.Handle("GET /api/v1/auth/session", protect(http.HandlerFunc(browser.BrowserSession)))
		mux.Handle("DELETE /api/v1/auth/session", protect(http.HandlerFunc(browser.BrowserLogout)))
		mux.Handle("GET /api/v1/auth/tokens", protect(http.HandlerFunc(tokens.List)))
		mux.Handle("POST /api/v1/auth/tokens", protect(http.HandlerFunc(tokens.Create)))
		mux.Handle("DELETE /api/v1/auth/tokens/{id}", protect(http.HandlerFunc(tokens.Revoke)))
		mux.Handle("GET /api/v1/teams", protect(http.HandlerFunc(t.List)))
		mux.Handle("POST /api/v1/teams", protect(middleware.RequireRoles("editor", "admin")(http.HandlerFunc(t.Create))))
		mux.Handle("GET /api/v1/teams/{id}/members", protect(http.HandlerFunc(t.Members)))
		mux.Handle("PUT /api/v1/teams/{id}/members", protect(http.HandlerFunc(t.Change)))
		mux.Handle("DELETE /api/v1/teams/{id}/members", protect(http.HandlerFunc(t.Change)))
	}
	return mux
}
