package handler

import (
	"net/http"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/topology/validator"
)

type TopologyHandler struct{}

func NewTopologyHandler() *TopologyHandler {
	return &TopologyHandler{}
}

// ValidateRequest — структура запроса на валидацию
type ValidateRequest = api.ValidateRequest

// Validate — POST /api/v1/validate
func (h *TopologyHandler) Validate(w http.ResponseWriter, r *http.Request) {
	var req ValidateRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}

	result := validator.Validate(&req.Topology)
	httpx.WriteJSON(w, http.StatusOK, result)
}

// Analyze — POST /api/v1/analyze (пока заглушка, дальше добавим топологическую сортировку)
func (h *TopologyHandler) Analyze(w http.ResponseWriter, r *http.Request) {
	var req api.ValidateRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	httpx.WriteError(w, http.StatusNotImplemented, "topology analysis is not implemented")
}
