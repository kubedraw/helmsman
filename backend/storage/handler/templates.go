package handler

import (
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/templates"
	"net/http"
	"strings"
)

type TemplateHandler struct{ Store *templates.Store }

func templateError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, templates.ErrNotFound):
		httpx.WriteError(w, 404, "template not found")
	case errors.Is(err, templates.ErrConflict):
		httpx.WriteError(w, 409, "template changed or name is already used")
	case errors.Is(err, templates.ErrQuota):
		httpx.WriteError(w, 429, "template quota exceeded")
	default:
		httpx.WriteError(w, 500, "template storage unavailable")
	}
}
func templateID(w http.ResponseWriter, r *http.Request) bool {
	if _, err := uuid.Parse(r.PathValue("id")); err != nil {
		httpx.WriteError(w, 400, "invalid template id")
		return false
	}
	return true
}
func (h *TemplateHandler) List(w http.ResponseWriter, r *http.Request) {
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.List(r.Context(), user)
	if err != nil {
		templateError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *TemplateHandler) Get(w http.ResponseWriter, r *http.Request) {
	if !templateID(w, r) {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.Get(r.Context(), r.PathValue("id"), user)
	if err != nil {
		templateError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *TemplateHandler) Save(w http.ResponseWriter, r *http.Request) {
	id := ""
	status := 201
	if r.Method == http.MethodPut {
		if !templateID(w, r) {
			return
		}
		id = r.PathValue("id")
		status = 200
	}
	var req api.SaveTemplateRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.Topology) == 0 || string(req.Topology) == "null" {
		httpx.WriteError(w, 400, "template graph is required")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httpx.WriteError(w, 400, "template name is required")
		return
	}
	if id != "" && req.ExpectedRevision == nil {
		httpx.WriteError(w, 400, "expected_revision is required when updating a template")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.Save(r.Context(), id, user, req)
	if err != nil {
		templateError(w, err)
		return
	}
	httpx.WriteJSON(w, status, v)
}
func (h *TemplateHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if !templateID(w, r) {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	if err := h.Store.Delete(r.Context(), r.PathValue("id"), user); err != nil {
		templateError(w, err)
		return
	}
	w.WriteHeader(204)
}
