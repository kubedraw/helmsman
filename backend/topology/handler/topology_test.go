package handler

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

func requestBody(t *testing.T) []byte {
	t.Helper()
	fixture, err := os.ReadFile("../../shared/topology/testdata/single.json")
	if err != nil {
		t.Fatal(err)
	}
	var graph api.Topology
	if err := json.Unmarshal(fixture, &graph); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(api.ValidateRequest{Topology: graph})
	if err != nil {
		t.Fatal(err)
	}
	return body
}
func TestValidationAndAnalysisResponsesMatchTheContract(t *testing.T) {
	handler := NewTopologyHandler()
	w := httptest.NewRecorder()
	handler.Validate(w, httptest.NewRequest("POST", "/api/v1/validate", strings.NewReader(string(requestBody(t)))))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if err := api.ValidateJSON("ValidateResponse", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	var response api.ValidateResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Valid || response.Errors == nil || len(response.Errors) != 0 {
		t.Fatal(response)
	}

	w = httptest.NewRecorder()
	handler.Analyze(w, httptest.NewRequest("POST", "/api/v1/analyze", strings.NewReader(string(requestBody(t)))))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if err := api.ValidateJSON("AnalyzeResponse", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	var analysis api.AnalyzeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &analysis); err != nil {
		t.Fatal(err)
	}
	if !analysis.Valid || len(analysis.NodeOrder) != 5 || len(analysis.Warnings) != 2 || analysis.Ha.Resilient {
		t.Fatal(analysis)
	}
}
func TestInvalidGraphsReturnDiagnosticsWithoutAPartialPlan(t *testing.T) {
	var body api.ValidateRequest
	if err := json.Unmarshal(requestBody(t), &body); err != nil {
		t.Fatal(err)
	}
	body.Topology.Edges = append(body.Topology.Edges, api.Edge{ID: "wrong", Source: "w1", Target: "cp"})
	encoded, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	NewTopologyHandler().Analyze(w, httptest.NewRequest("POST", "/api/v1/analyze", strings.NewReader(string(encoded))))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	var result api.AnalyzeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Valid || len(result.Errors) == 0 || len(result.NodeOrder) != 0 || len(result.Stages) != 0 || len(result.Dependencies) != 0 {
		t.Fatal(result)
	}
	if err := api.ValidateJSON("AnalyzeResponse", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}
