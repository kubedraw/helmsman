package handler

import (
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/templates"
	"net/http"
)

func (h *ProjectHandler) Routes(cfg *config.Config, stores ...*templates.Store) http.Handler {
	mux := httpx.NewRouter()
	mux.HandleFunc("GET /health", httpx.HealthHandler("storage"))
	protect := middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)
	write := func(fn http.HandlerFunc) http.Handler {
		return protect(middleware.RequireRoles(auth.RoleEditor, auth.RoleAdmin)(fn))
	}
	mux.Handle("GET /api/v1/projects", protect(http.HandlerFunc(h.List)))
	mux.Handle("GET /api/v1/projects/{id}", protect(http.HandlerFunc(h.GetByID)))
	mux.Handle("POST /api/v1/projects", protect(http.HandlerFunc(h.Create)))
	mux.Handle("PUT /api/v1/projects/{id}", protect(http.HandlerFunc(h.Update)))
	mux.Handle("DELETE /api/v1/projects/{id}", protect(http.HandlerFunc(h.Delete)))
	mux.Handle("GET /api/v1/projects/{id}/revisions", protect(http.HandlerFunc(h.ListRevisions)))
	mux.Handle("GET /api/v1/projects/{id}/revisions/{revision}", protect(http.HandlerFunc(h.GetRevision)))
	mux.Handle("POST /api/v1/projects/{id}/revisions/{revision}/restore", protect(http.HandlerFunc(h.RestoreRevision)))
	if len(stores) > 0 {
		h := &TemplateHandler{Store: stores[0]}
		mux.Handle("GET /api/v1/templates", protect(http.HandlerFunc(h.List)))
		mux.Handle("GET /api/v1/templates/{id}", protect(http.HandlerFunc(h.Get)))
		mux.Handle("POST /api/v1/templates", write(h.Save))
		mux.Handle("PUT /api/v1/templates/{id}", write(h.Save))
		mux.Handle("DELETE /api/v1/templates/{id}", protect(http.HandlerFunc(h.Delete)))
	}
	return mux
}
