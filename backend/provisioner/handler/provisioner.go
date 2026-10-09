package handler

import (
	"maps"
	"net/http"

	"github.com/kubedraw/helmsman/backend/provisioner/generator"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/errors"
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

	ordered := analysis.Ordered(&effective, result)
	kubeadmConfig, err := generator.GenerateKubeadmConfig(&ordered, req.KubernetesVersion)
	if err != nil {
		httpx.WriteAppError(w, errors.NewBadRequest(err.Error()))
		return
	}

	resp := GenerateResponse{
		KubeadmConfig:   kubeadmConfig,
		ProvisionScript: generator.GenerateProvisionScript(),
		JoinScript:      generator.GenerateJoinScript(),
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}
