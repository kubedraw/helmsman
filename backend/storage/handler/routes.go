package handler

import (
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"net/http"
)

func (h *ProjectHandler) Routes(cfg *config.Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	protect := middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)
	write := func(fn http.HandlerFunc) http.Handler {
		return protect(middleware.RequireRoles(auth.RoleEditor, auth.RoleAdmin)(fn))
	}
	mux.Handle("GET /projects", protect(http.HandlerFunc(h.List)))
	mux.Handle("GET /projects/{id}", protect(http.HandlerFunc(h.GetByID)))
	mux.Handle("POST /projects", write(h.Create))
	mux.Handle("PUT /projects/{id}", write(h.Update))
	mux.Handle("DELETE /projects/{id}", write(h.Delete))
	return mux
}
