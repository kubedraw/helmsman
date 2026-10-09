package handler

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"gopkg.in/yaml.v3"
)

func loadGraph(t *testing.T, name string) api.Topology {
	t.Helper()
	body, err := os.ReadFile("../../shared/topology/testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var graph api.Topology
	if err = json.Unmarshal(body, &graph); err != nil {
		t.Fatal(err)
	}
	return graph
}
func TestGenerationRejectsTheSameGraphErrorsAsAnalysis(t *testing.T) {
	graph := loadGraph(t, "single")
	graph.Edges[0].Source = "w1"
	body, _ := json.Marshal(api.GenerateRequest{Topology: graph})
	response := httptest.NewRecorder()
	NewProvisionerHandler().Generate(response, httptest.NewRequest("POST", "/api/v1/generate", strings.NewReader(string(body))))
	if response.Code != 400 {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	var result api.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Error.Code != api.ValidationFailed || !reflect.DeepEqual(result.Error.Details, analysis.Analyze(&graph).Errors) {
		t.Fatal(result)
	}
}
func TestExternalEtcdIsPresentInGeneratedClusterConfiguration(t *testing.T) {
	graph := loadGraph(t, "ha-template")
	for i, domain := range []string{"zone-a", "zone-b", "zone-c"} {
		id := "etcd-" + domain
		node := api.Node{ID: id, Type: "etcd", Name: id, IP: "10.0.1." + string(rune('1'+i)), Properties: map[string]string{"hostname": id, "mode": "external", "failureDomain": domain}}
		graph.Nodes = append(graph.Nodes, node)
		for _, cp := range graph.Nodes {
			if cp.Type == "control-plane" {
				graph.Edges = append(graph.Edges, api.Edge{ID: id + "-" + cp.ID, Source: id, Target: cp.ID})
			}
		}
	}
	body, _ := json.Marshal(api.GenerateRequest{Topology: graph})
	response := httptest.NewRecorder()
	NewProvisionerHandler().Generate(response, httptest.NewRequest("POST", "/api/v1/generate", strings.NewReader(string(body))))
	if response.Code != 200 {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	var result api.GenerateResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(result.KubeadmConfig))
	var init, cluster map[string]interface{}
	if err := decoder.Decode(&init); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(&cluster); err != nil {
		t.Fatal(err)
	}
	external := cluster["etcd"].(map[string]interface{})["external"].(map[string]interface{})
	endpoints := external["endpoints"].([]interface{})
	if len(endpoints) != 3 || external["caFile"] != "/etc/kubernetes/pki/etcd/ca.crt" || external["certFile"] != "/etc/kubernetes/pki/apiserver-etcd-client.crt" {
		t.Fatal(external)
	}
	if cluster["controlPlaneEndpoint"] != "10.0.0.5:6443" || init["localAPIEndpoint"].(map[string]interface{})["advertiseAddress"] != "10.0.0.10" {
		t.Fatal(result.KubeadmConfig)
	}
}

func TestGenerationUsesTheCanonicalAnalyzedEndpoint(t *testing.T) {
	graph := loadGraph(t, "single")
	graph.Nodes[0].Properties["port"] = "6.443e3"
	body, _ := json.Marshal(api.GenerateRequest{Topology: graph})
	response := httptest.NewRecorder()
	NewProvisionerHandler().Generate(response, httptest.NewRequest("POST", "/api/v1/generate", strings.NewReader(string(body))))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "10.0.0.5:6443") {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
}
