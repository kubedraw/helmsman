package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/generator"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"net/http"
	"strconv"
	"time"
)

type JobHandler struct {
	Store            *jobs.Store
	ExecutionEnabled bool
}

func jobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		httpx.WriteError(w, 404, "job or project not found")
	case errors.Is(err, jobs.ErrConflict):
		httpx.WriteError(w, 409, "graph revision changed or project already has an active job")
	case errors.Is(err, jobs.ErrQuota):
		httpx.WriteError(w, 429, "job queue quota exceeded")
	default:
		httpx.WriteError(w, 500, "job storage unavailable")
	}
}
func (h *JobHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, _ := middleware.GetUserID(r.Context())
	var req api.CreateJobRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Mode != "simulation" && (req.Mode != "execution" || !h.ExecutionEnabled) {
		httpx.WriteError(w, 400, "execution is not configured")
		return
	}
	if req.Mode == "execution" && !middleware.HasScope(r.Context(), "execution:run") {
		httpx.WriteError(w, 403, "execution:run scope required")
		return
	}
	seconds := 300
	if req.Mode == "execution" {
		seconds = 7200
	}
	if req.TimeoutSeconds != nil {
		seconds = *req.TimeoutSeconds
	}
	j, err := h.Store.Create(r.Context(), user, req.ProjectID, req.GraphRevision, req.Mode, seconds)
	if err != nil {
		jobError(w, err)
		return
	}
	httpx.WriteJSON(w, 202, j)
}
func (h *JobHandler) List(w http.ResponseWriter, r *http.Request) {
	user, _ := middleware.GetUserID(r.Context())
	project := r.URL.Query().Get("project_id")
	if project != "" {
		if _, e := uuid.Parse(project); e != nil {
			httpx.WriteError(w, 400, "invalid project id")
			return
		}
	}
	list, err := h.Store.List(r.Context(), user, project)
	if err != nil {
		jobError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, list)
}
func (h *JobHandler) Get(w http.ResponseWriter, r *http.Request) {
	if _, e := uuid.Parse(r.PathValue("id")); e != nil {
		httpx.WriteError(w, 400, "invalid job id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	j, err := h.Store.Get(r.Context(), r.PathValue("id"), user)
	if err != nil {
		jobError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, j)
}
func (h *JobHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	if _, e := uuid.Parse(r.PathValue("id")); e != nil {
		httpx.WriteError(w, 400, "invalid job id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	j, err := h.Store.Cancel(r.Context(), r.PathValue("id"), user)
	if err != nil {
		jobError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, j)
}
func (h *JobHandler) Events(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, e := uuid.Parse(id); e != nil {
		httpx.WriteError(w, 400, "invalid job id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	raw := r.Header.Get("Last-Event-ID")
	if raw == "" {
		raw = r.URL.Query().Get("after")
	}
	var after int64
	if raw != "" {
		var err error
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			httpx.WriteError(w, 400, "invalid event cursor")
			return
		}
	}
	if _, err := h.Store.Get(r.Context(), id, user); err != nil {
		jobError(w, err)
		return
	}
	ctrl := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	// A reconnect revalidates credentials; one connection lives at most a minute.
	lifetime := time.Minute
	if expiry := middleware.TokenExpiry(r.Context()); !expiry.IsZero() && time.Until(expiry) < lifetime {
		lifetime = time.Until(expiry)
	}
	if lifetime <= 0 {
		return
	}
	deadline := time.NewTimer(lifetime)
	defer deadline.Stop()
	for {
		items, err := h.Store.Events(r.Context(), id, user, after)
		if err != nil {
			return
		}
		_ = ctrl.SetWriteDeadline(time.Now().Add(15 * time.Second))
		for _, v := range items {
			body, _ := json.Marshal(v)
			if _, err = fmt.Fprintf(w, "id: %d\nevent: job\ndata: %s\n\n", v.Sequence, body); err != nil {
				return
			}
			after = v.Sequence
		}
		if len(items) == 0 {
			if _, err = fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
		}
		if err = ctrl.Flush(); err != nil {
			return
		}
		if len(items) == 200 {
			continue
		}
		j, err := h.Store.Get(r.Context(), id, user)
		if err != nil || jobs.Terminal(j.Status) {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
		}
	}
}
func Simulate(ctx context.Context, c *jobs.Claimed, emit func(string, string, string, string) error) (string, error) {
	return simulateWithResult(ctx, c, emit, nil)
}
func simulateWithResult(ctx context.Context, c *jobs.Claimed, emit func(string, string, string, string) error, save func(jobs.Result) error) (string, error) {
	var graph api.Topology
	if err := json.Unmarshal(c.Job.Topology, &graph); err != nil {
		return "invalid_graph", err
	}
	result := analysis.Analyze(&graph)
	if err := emit("simulation", "Checking the captured graph; no hosts will be contacted", "", "running"); err != nil {
		return "", err
	}
	if !result.Valid {
		for _, v := range result.Errors {
			if err := emit("validation", v.Field+": "+v.Message, "", "failed"); err != nil {
				return "", err
			}
		}
		return "invalid_topology", errors.New("invalid topology")
	}
	bundle, issues, err := generator.Generate(graph, result)
	if err != nil {
		return "generation_failed", err
	}
	if len(issues) > 0 {
		for _, v := range issues {
			if err := emit("validation", v.Field+": "+v.Message, "", "failed"); err != nil {
				return "", err
			}
		}
		return "invalid_settings", errors.New("invalid settings")
	}
	if save != nil {
		if err := save(jobs.Result{Analysis: result, Bundle: bundle}); err != nil {
			return "artifact_storage_failed", err
		}
	}
	done := map[string]bool{}
	files := map[string]bool{}
	for _, a := range bundle.Artifacts {
		files[a.Path] = true
	}
	for _, step := range bundle.Steps {
		if err := ctx.Err(); err != nil {
			return "cancelled", err
		}
		if !files[step.ArtifactPath] {
			return "invalid_plan", errors.New("missing script")
		}
		for _, d := range step.DependsOn {
			if !done[d] {
				return "invalid_plan", errors.New("dependency order invalid")
			}
		}
		if err := emit("step", step.Title+" — script and dependencies verified; not executed", step.Id, "verified"); err != nil {
			return "", err
		}
		done[step.Id] = true
	}
	if err := emit("simulation", "Plan verified. Host availability and installed components were not tested.", "", "verified"); err != nil {
		return "", err
	}
	return "plan_verified", nil
}

func (h *JobHandler) Capabilities(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, api.ExecutionCapabilities{Enabled: h.ExecutionEnabled && middleware.HasScope(r.Context(), "execution:run")})
}
