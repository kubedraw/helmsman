package handler

import (
	"net/http"

	"github.com/kubedraw/helmsman/backend/provisioner/generator"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/errors"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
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

	kubeadmConfig, err := generator.GenerateKubeadmConfig(&req.Topology, req.KubernetesVersion)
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
