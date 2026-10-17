package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/storage/repository"
)

func revisionParameter(w http.ResponseWriter, r *http.Request) (int64, bool) {
	revision, err := strconv.ParseInt(r.PathValue("revision"), 10, 64)
	if err != nil || revision < 1 {
		httpx.WriteError(w, 400, "invalid project revision")
		return 0, false
	}
	return revision, true
}
func (h *ProjectHandler) historyRepository(w http.ResponseWriter) (repository.ProjectHistoryRepository, bool) {
	repo, ok := h.repo.(repository.ProjectHistoryRepository)
	if !ok {
		httpx.WriteError(w, 503, "project history unavailable")
	}
	return repo, ok
}
func (h *ProjectHandler) ListRevisions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	before, limit := int64(0), 20
	query := r.URL.Query()
	for name, values := range query {
		if (name != "before" && name != "limit") || len(values) != 1 {
			httpx.WriteError(w, 400, "invalid history query")
			return
		}
		value, err := strconv.ParseInt(values[0], 10, 64)
		if err != nil || value < 1 || name == "limit" && value > 100 {
			httpx.WriteError(w, 400, "invalid history page")
			return
		}
		if name == "before" {
			before = value
		} else {
			limit = int(value)
		}
	}
	repo, ok := h.historyRepository(w)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	page, err := repo.ListRevisions(r.Context(), p.ID, user, before, limit)
	if err != nil {
		httpx.WriteError(w, 500, "project history unavailable")
		return
	}
	httpx.WriteJSON(w, 200, page)
}
func (h *ProjectHandler) GetRevision(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	revision, ok := revisionParameter(w, r)
	if !ok {
		return
	}
	repo, ok := h.historyRepository(w)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	value, err := repo.GetRevision(r.Context(), p.ID, user, revision)
	if err != nil {
		httpx.WriteError(w, 500, "project history unavailable")
		return
	}
	if value == nil {
		httpx.WriteError(w, 404, "project revision not found")
		return
	}
	httpx.WriteJSON(w, 200, value)
}
func (h *ProjectHandler) RestoreRevision(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	if !canWriteProject(r, p) {
		httpx.WriteError(w, 403, "insufficient project permissions")
		return
	}
	revision, ok := revisionParameter(w, r)
	if !ok {
		return
	}
	var req api.RestoreProjectRevisionRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	repo, ok := h.historyRepository(w)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	value, err := repo.RestoreRevision(r.Context(), p.ID, user, revision, req.ExpectedRevision)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrConflict):
			httpx.WriteError(w, 409, "project changed or permissions were revoked")
		case errors.Is(err, repository.ErrInvalidRevision):
			httpx.WriteError(w, 400, "saved graph is incompatible with the current API")
		case errors.Is(err, repository.ErrRevisionNotFound):
			httpx.WriteError(w, 404, "project revision not found")
		default:
			httpx.WriteError(w, 500, "project restore unavailable")
		}
		return
	}
	httpx.WriteJSON(w, 200, value)
}
