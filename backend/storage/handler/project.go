package handler

import (
	"go.uber.org/zap"
	"net/http"
	"strconv"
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
	if req.TeamID == nil && middleware.GetRole(r.Context()) != "editor" && middleware.GetRole(r.Context()) != "admin" {
		httpx.WriteError(w, 403, "insufficient project permissions")
		return
	}
	project := &repository.Project{TeamID: req.TeamID, ID: uuid.New().String(), Name: req.Name, Description: req.Description, UserID: userID, Topology: req.Topology, Status: "draft"}
	if err := h.repo.Create(project); err != nil {
		zap.L().Error("Failed to create project", zap.Error(err))
		if err == repository.ErrForbidden {
			httpx.WriteError(w, 403, "insufficient project permissions")
		} else {
			httpx.WriteAppError(w, errors.NewInternal(err))
		}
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
	if project == nil || (project.TeamID == nil && project.UserID != userID) || (project.TeamID != nil && project.AccessRole == "") {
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
func canWriteProject(r *http.Request, p *repository.Project) bool {
	if p.TeamID != nil {
		return p.AccessRole == "owner" || p.AccessRole == "admin" || p.AccessRole == "editor"
	}
	return middleware.GetRole(r.Context()) == "editor" || middleware.GetRole(r.Context()) == "admin"
}
func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	project, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	if !canWriteProject(r, project) {
		httpx.WriteError(w, 403, "insufficient project permissions")
		return
	}
	var req api.UpdateProjectRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.ExpectedRevision != project.Revision {
		httpx.WriteError(w, 409, "project changed; open the server version or save a copy")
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
	user, _ := middleware.GetUserID(r.Context())
	var updateErr error
	if repo, ok := h.repo.(repository.AccessRepository); ok {
		updateErr = repo.UpdateAs(project, user)
	} else {
		updateErr = h.repo.Update(project)
	}
	if err := updateErr; err != nil {
		if err == repository.ErrConflict {
			httpx.WriteError(w, 409, "project changed or permissions were revoked")
		} else {
			httpx.WriteAppError(w, errors.NewInternal(err))
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, project)
}
func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project, ok := h.ownedProject(w, r)
	if !ok {
		return
	}
	if !canWriteProject(r, project) {
		httpx.WriteError(w, 403, "insufficient project permissions")
		return
	}
	values := r.URL.Query()["expected_revision"]
	if len(values) != 1 {
		httpx.WriteError(w, 400, "expected_revision must be a positive integer")
		return
	}
	revision, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || revision < 1 {
		httpx.WriteError(w, 400, "expected_revision must be a positive integer")
		return
	}
	if revision != project.Revision {
		httpx.WriteError(w, 409, "project changed; open the server version before deleting")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	var deleteErr error
	if repo, ok := h.repo.(repository.AccessRepository); ok {
		deleteErr = repo.DeleteAs(project.ID, user, revision)
	} else {
		deleteErr = h.repo.Delete(project.ID, user, revision)
	}
	if err := deleteErr; err != nil {
		if err == repository.ErrConflict {
			httpx.WriteError(w, 409, "project changed, has an active job or permissions were revoked")
		} else {
			httpx.WriteAppError(w, errors.NewInternal(err))
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
