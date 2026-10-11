package handler

import (
	"github.com/kubedraw/helmsman/backend/auth/sso"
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
		t := &TeamHandler{Store: stores[0]}
		protect := middleware.AuthMiddleware(h.cfg.JWTSecret, h.cfg.JWTIssuer, h.cfg.JWTAudience)
		mux.Handle("GET /api/v1/teams", protect(http.HandlerFunc(t.List)))
		mux.Handle("POST /api/v1/teams", protect(middleware.RequireRoles("editor", "admin")(http.HandlerFunc(t.Create))))
		mux.Handle("GET /api/v1/teams/{id}/members", protect(http.HandlerFunc(t.Members)))
		mux.Handle("PUT /api/v1/teams/{id}/members", protect(http.HandlerFunc(t.Change)))
		mux.Handle("DELETE /api/v1/teams/{id}/members", protect(http.HandlerFunc(t.Change)))
	}
	return mux
}
