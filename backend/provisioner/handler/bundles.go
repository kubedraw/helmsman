package handler

import (
	"errors"
	"mime"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/bundles"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
)

type BundleHandler struct{ Store *bundles.Store }

func bundleID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, 400, "invalid project or bundle id")
		return "", false
	}
	return id.String(), true
}
func bundleError(w http.ResponseWriter, err error, issues ...api.FieldError) {
	switch {
	case errors.Is(err, bundles.ErrNotFound):
		httpx.WriteError(w, 404, "project, revision or package not found")
	case errors.Is(err, bundles.ErrForbidden):
		httpx.WriteError(w, 403, "project write access required")
	case errors.Is(err, bundles.ErrQuota):
		httpx.WriteError(w, 429, "project package limit reached; delete an unneeded package")
	case errors.Is(err, bundles.ErrValidation):
		httpx.WriteErrorCode(w, 400, api.ValidationFailed, "saved topology cannot be generated", issues...)
	default:
		httpx.WriteError(w, 500, "package storage unavailable")
	}
}
func (h *BundleHandler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := bundleID(w, r)
	if !ok {
		return
	}
	if !middleware.HasScope(r.Context(), "generation:write") {
		httpx.WriteError(w, 403, "generation:write scope required")
		return
	}
	var req api.CreateProjectBundleRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	value, issues, err := h.Store.Create(r.Context(), id, user, req.Revision)
	if err != nil {
		bundleError(w, err, issues...)
		return
	}
	httpx.WriteJSON(w, 201, value)
}
func (h *BundleHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := bundleID(w, r)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	value, err := h.Store.List(r.Context(), id, user)
	if err != nil {
		bundleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, value)
}
func (h *BundleHandler) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := bundleID(w, r)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	value, err := h.Store.Get(r.Context(), id, user)
	if err != nil {
		bundleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, value)
}
func (h *BundleHandler) Download(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := bundleID(w, r)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	value, body, err := h.Store.Download(r.Context(), id, user)
	if err != nil {
		bundleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": id + ".tar"}))
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("X-Artifact-SHA256", value.Sha256)
	w.Header().Set("X-Project-ID", value.ProjectID)
	w.Header().Set("X-Project-Revision", strconv.FormatInt(value.Revision, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
func (h *BundleHandler) Delete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := bundleID(w, r)
	if !ok {
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	if err := h.Store.Delete(r.Context(), id, user); err != nil {
		bundleError(w, err)
		return
	}
	w.WriteHeader(204)
}
