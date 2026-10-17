package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"mime"
	"net/http"
	"path"
)

func (h *JobHandler) Result(w http.ResponseWriter, r *http.Request) {
	if _, e := uuid.Parse(r.PathValue("id")); e != nil {
		httpx.WriteError(w, 400, "invalid job id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.Result(r.Context(), r.PathValue("id"), user)
	if err != nil {
		jobError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *JobHandler) Artifacts(w http.ResponseWriter, r *http.Request) {
	if _, e := uuid.Parse(r.PathValue("id")); e != nil {
		httpx.WriteError(w, 400, "invalid job id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	v, err := h.Store.Artifacts(r.Context(), r.PathValue("id"), user)
	if err != nil {
		jobError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *JobHandler) Download(w http.ResponseWriter, r *http.Request) {
	if _, e := uuid.Parse(r.PathValue("id")); e != nil {
		httpx.WriteError(w, 400, "invalid artifact id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	name, body, err := h.Store.Artifact(r.Context(), r.PathValue("id"), user)
	if err != nil {
		jobError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Artifact-SHA256", fmt.Sprintf("%x", sha256.Sum256(body)))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
func (h *JobHandler) Logs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, e := uuid.Parse(id); e != nil {
		httpx.WriteError(w, 400, "invalid job id")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	if _, err := h.Store.Get(r.Context(), id, user); err != nil {
		jobError(w, err)
		return
	}
	// A log is a JSONL export of persisted events, independent of an active SSE connection.
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": id + ".jsonl"}))
	w.Header().Set("Cache-Control", "private, no-store")
	var after int64
	for {
		events, err := h.Store.Events(r.Context(), id, user, after)
		if err != nil {
			return
		}
		for _, event := range events {
			data, e := json.Marshal(event)
			if e != nil {
				return
			}
			if _, e = fmt.Fprintf(w, "%s\n", data); e != nil {
				return
			}
			after = event.Sequence
		}
		if len(events) < 200 {
			return
		}
	}
}
func SimulationProcessor(store *jobs.Store) jobs.Processor {
	return func(ctx context.Context, c *jobs.Claimed, emit func(string, string, string, string) error) (string, error) {
		return simulateWithResult(ctx, c, emit, func(r jobs.Result) error { return store.SaveResult(ctx, c, r) })
	}
}
