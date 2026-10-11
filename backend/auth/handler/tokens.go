package handler

import (
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/auth/tokens"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"net/http"
	"strings"
)

type TokenHandler struct {
	Store  *tokens.Store
	Config *config.Config
}

func tokenError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, tokens.ErrNotFound):
		httpx.WriteError(w, 404, "token not found")
	case errors.Is(e, tokens.ErrInvalid):
		httpx.WriteError(w, 400, "invalid token name, scopes or expiry (1 minute to 90 days)")
	case errors.Is(e, tokens.ErrQuota):
		httpx.WriteError(w, 429, "API token quota exceeded")
	default:
		httpx.WriteError(w, 500, "token operation failed")
	}
}
func tokenUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	if middleware.APITokenID(r.Context()) != "" {
		httpx.WriteError(w, 403, "session login required")
		return "", false
	}
	id, ok := middleware.GetUserID(r.Context())
	if !ok {
		httpx.WriteError(w, 401, "unauthorized")
	}
	return id, ok
}
func (h *TokenHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := tokenUser(w, r)
	if !ok {
		return
	}
	var req api.CreateAPITokenRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	metadata, raw, e := h.Store.Create(r.Context(), user, req.Name, req.Scopes, req.ExpiresAt)
	if e != nil {
		tokenError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 201, map[string]any{"metadata": metadata, "token": raw})
}
func (h *TokenHandler) List(w http.ResponseWriter, r *http.Request) {
	user, ok := tokenUser(w, r)
	if !ok {
		return
	}
	items, e := h.Store.List(r.Context(), user)
	if e != nil {
		tokenError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}
func (h *TokenHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	user, ok := tokenUser(w, r)
	if !ok {
		return
	}
	id, e := uuid.Parse(r.PathValue("id"))
	if e != nil || id == uuid.Nil {
		httpx.WriteError(w, 400, "invalid token ID")
		return
	}
	if e = h.Store.Revoke(r.Context(), user, id.String()); e != nil {
		tokenError(w, e)
		return
	}
	w.WriteHeader(204)
}
func (h *TokenHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		Token string `json:"token"`
	}
	// Internal body has its own contract and is excluded from public OpenAPI.
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || auth.VerifyServiceProof(req.Token, parts[1], h.Config.JWTSecret) != nil {
		httpx.WriteError(w, 401, "invalid service authorization")
		return
	}
	c, e := h.Store.Resolve(r.Context(), req.Token, h.Config.JWTIssuer, h.Config.JWTAudience)
	if e != nil {
		httpx.WriteError(w, 401, "invalid API credential")
		return
	}
	proof, e := auth.IssueAPIProof(*c, h.Config.JWTSecret)
	if e != nil {
		httpx.WriteError(w, 500, "credential verification failed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 200, map[string]string{"proof": proof})
}
