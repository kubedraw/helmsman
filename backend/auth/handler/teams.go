package handler

import (
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"net/http"
	"strings"
)

type TeamHandler struct{ Store *teams.Store }

func teamError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, teams.ErrNotFound):
		httpx.WriteError(w, 404, "team or member not found")
	case errors.Is(err, teams.ErrForbidden):
		httpx.WriteError(w, 403, "insufficient team permissions")
	case errors.Is(err, teams.ErrQuota):
		httpx.WriteError(w, 429, "team quota exceeded")
	default:
		httpx.WriteError(w, 500, "team storage unavailable")
	}
}
func (h *TeamHandler) List(w http.ResponseWriter, r *http.Request) {
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.List(r.Context(), user)
	if err != nil {
		teamError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *TeamHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req api.CreateTeamRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httpx.WriteError(w, 400, "team name is required")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.Create(r.Context(), user, req.Name)
	if err != nil {
		teamError(w, err)
		return
	}
	httpx.WriteJSON(w, 201, v)
}
func (h *TeamHandler) Members(w http.ResponseWriter, r *http.Request) {
	if _, err := uuid.Parse(r.PathValue("id")); err != nil {
		httpx.WriteError(w, 400, "invalid team id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.Members(r.Context(), r.PathValue("id"), user)
	if err != nil {
		teamError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *TeamHandler) Change(w http.ResponseWriter, r *http.Request) {
	if _, err := uuid.Parse(r.PathValue("id")); err != nil {
		httpx.WriteError(w, 400, "invalid team id")
		return
	}
	var req api.ChangeMemberRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if !validEmail(req.Email) {
		httpx.WriteError(w, 400, "invalid member email")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	if err := h.Store.Change(r.Context(), r.PathValue("id"), user, req.Email, req.Role, r.Method == http.MethodDelete); err != nil {
		teamError(w, err)
		return
	}
	w.WriteHeader(204)
}
