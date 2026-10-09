package handler

import (
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/errors"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/storage/repository"
)

type ProjectHandler struct{ repo repository.ProjectRepository }

func NewProjectHandler(repo repository.ProjectRepository) *ProjectHandler {
	return &ProjectHandler{repo: repo}
}

type CreateProjectRequest = api.CreateProjectRequest

func (h *ProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		httpx.WriteAppError(w, errors.NewUnauthorized("unauthorized"))
		return
	}
	var req CreateProjectRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 255 {
		httpx.WriteAppError(w, errors.NewBadRequest("name must contain 1 to 255 characters"))
		return
	}
	project := &repository.Project{ID: uuid.New().String(), Name: req.Name, Description: req.Description, UserID: userID, Topology: req.Topology, Status: "draft"}
	if err := h.repo.Create(project); err != nil {
		slog.Error("Failed to create project", "error", err)
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, project)
}
func (h *ProjectHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		httpx.WriteAppError(w, errors.NewUnauthorized("unauthorized"))
		return
	}
	projects, err := h.repo.List(userID)
	if err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	if projects == nil {
		projects = []repository.Project{}
	}
	httpx.WriteJSON(w, http.StatusOK, projects)
}

// Foreign and missing projects share the same response to avoid leaking existence.
func (h *ProjectHandler) ownedProject(w http.ResponseWriter, r *http.Request) (*repository.Project, bool) {
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		httpx.WriteAppError(w, errors.NewUnauthorized("unauthorized"))
		return nil, false
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		httpx.WriteAppError(w, errors.NewBadRequest("invalid project id"))
		return nil, false
	}
	project, err := h.repo.GetByID(id, userID)
	if err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return nil, false
	}
	if project == nil || project.UserID != userID {
		httpx.WriteAppError(w, errors.NewNotFound("project", id))
		return nil, false
	}
	return project, true
}
func (h *ProjectHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	project, ok := h.ownedProject(w, r)
	if ok {
		httpx.WriteJSON(w, http.StatusOK, project)
	}
}
func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	project, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	var req api.UpdateProjectRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 255 {
			httpx.WriteAppError(w, errors.NewBadRequest("name must contain 1 to 255 characters"))
			return
		}
		project.Name = name
	}
	if req.Description != nil {
		project.Description = *req.Description
	}
	if req.Topology != nil {
		project.Topology = req.Topology
	}
	if err := h.repo.Update(project); err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, project)
}
func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	if err := h.repo.Delete(project.ID, project.UserID); err != nil {
		httpx.WriteAppError(w, errors.NewInternal(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
