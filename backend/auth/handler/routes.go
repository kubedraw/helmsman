package handler

import (
	"net/http"

	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

func (h *AuthHandler) Routes() http.Handler {
	mux := httpx.NewRouter()
	mux.HandleFunc("GET /health", httpx.HealthHandler("auth"))
	mux.HandleFunc("POST /api/v1/auth/register", h.Register)
	mux.HandleFunc("POST /api/v1/auth/login", h.Login)
	return mux
}
