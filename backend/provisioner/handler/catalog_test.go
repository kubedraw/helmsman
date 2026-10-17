package handler

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/catalog"
)

func generateBody(properties map[string]string, override string, cni bool) []byte {
	fixture, err := os.ReadFile("../../shared/topology/testdata/single.json")
	if err != nil {
		panic(err)
	}
	var graph api.Topology
	if err := json.Unmarshal(fixture, &graph); err != nil {
		panic(err)
	}
	graph.Nodes[1].Properties = properties
	if cni {
		graph.Nodes[4].Properties["provider"] = "cilium"
		graph.Nodes[4].Properties["version"] = "1.20.2"
		graph.Nodes[4].Properties["encapsulation"] = "vxlan"
	}
	body, _ := json.Marshal(api.GenerateRequest{Topology: graph, KubernetesVersion: override})
	return body
}
func TestGenerationUsesCatalogVersionAndKubeadmV1Beta4(t *testing.T) {
	response := httptest.NewRecorder()
	NewProvisionerHandler().Generate(response, httptest.NewRequest("POST", "/api/v1/generate", strings.NewReader(string(generateBody(nil, "", false)))))
	if response.Code != 200 {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	var result api.GenerateResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.KubeadmConfig, "kubeadm.k8s.io/v1beta4") || strings.Contains(result.KubeadmConfig, "v1beta3") ||
		!strings.Contains(result.KubeadmConfig, "kubernetesVersion: v"+catalog.DefaultProperty(api.NodeTypeControlPlane, "k8sVersion")) {
		t.Fatal(result.KubeadmConfig)
	}
}
func TestGenerationRejectsCatalogErrorsAndValidatesVersionOverrides(t *testing.T) {
	for _, tc := range []struct {
		properties map[string]string
		override   string
		cni        bool
		want       int
	}{
		{map[string]string{"k8sVersion": "1.31.0"}, "", false, 400},
		{map[string]string{"svcCidr": "bad"}, "", false, 400},
		{nil, "1.37.1", true, 400},
		{map[string]string{"k8sVersion": "1.37.1"}, "v1.35.9", true, 200},
	} {
		response := httptest.NewRecorder()
		NewProvisionerHandler().Generate(response, httptest.NewRequest("POST", "/api/v1/generate", strings.NewReader(string(generateBody(tc.properties, tc.override, tc.cni)))))
		if response.Code != tc.want {
			t.Fatalf("status=%d want=%d body=%s", response.Code, tc.want, response.Body.String())
		}
		if tc.want == 400 {
			if err := api.ValidateJSON("ErrorResponse", response.Body.Bytes()); err != nil {
				t.Fatal(err)
			}
			var result api.ErrorResponse
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Error(err)
			}
			if result.Error.Code != api.ValidationFailed || len(result.Error.Details) == 0 {
				t.Fatal("missing catalog field errors")
			}
		}
	}
}
