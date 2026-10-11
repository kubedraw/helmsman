package handler

import (
	"maps"
	"net/http"

	"github.com/kubedraw/helmsman/backend/provisioner/generator"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
)

type ProvisionerHandler struct{}

func NewProvisionerHandler() *ProvisionerHandler {
	return &ProvisionerHandler{}
}

type GenerateRequest = api.GenerateRequest
type GenerateResponse = api.GenerateResponse

func (h *ProvisionerHandler) Generate(w http.ResponseWriter, r *http.Request) {
	var req GenerateRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}

	// Validate the effective version, including an explicit generation override.
	effective := req.Topology
	if req.KubernetesVersion != "" {
		effective.Nodes = append([]api.Node{}, effective.Nodes...)
		for i := range effective.Nodes {
			if effective.Nodes[i].Type == api.NodeTypeControlPlane {
				effective.Nodes[i].Properties = maps.Clone(effective.Nodes[i].Properties)
				if effective.Nodes[i].Properties == nil {
					effective.Nodes[i].Properties = map[string]string{}
				}
				effective.Nodes[i].Properties["k8sVersion"] = req.KubernetesVersion
			}
		}
	}
	result := analysis.Analyze(&effective)
	if !result.Valid {
		httpx.WriteErrorCode(w, http.StatusBadRequest, api.ValidationFailed, "topology analysis failed", result.Errors...)
		return
	}

	response, issues, err := generator.Generate(effective, result)
	if len(issues) > 0 {
		httpx.WriteErrorCode(w, http.StatusBadRequest, api.ValidationFailed, "installation settings are invalid", issues...)
		return
	}
	if err != nil {
		httpx.WriteErrorCode(w, http.StatusInternalServerError, api.InternalError, "artifact generation failed")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}
