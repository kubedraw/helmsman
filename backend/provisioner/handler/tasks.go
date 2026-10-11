package handler

import (
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"net/http"
)

func (h *JobHandler) Tasks(w http.ResponseWriter, r *http.Request) {
	id, e := uuid.Parse(r.PathValue("id"))
	if e != nil || id == uuid.Nil {
		httpx.WriteError(w, 400, "invalid job ID")
		return
	}
	user, _ := middleware.GetUserID(r.Context())
	items, e := h.Store.Tasks(r.Context(), id.String(), user)
	if e != nil {
		jobError(w, e)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}
