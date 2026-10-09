package handler

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

const validTopology = "{\"topology\":{\"nodes\":[{\"id\":\"cp\",\"type\":\"control-plane\",\"name\":\"cp\",\"ip\":\"10.0.0.1\"},{\"id\":\"worker\",\"type\":\"worker\",\"name\":\"worker\"},{\"id\":\"cni\",\"type\":\"cni\",\"name\":\"CNI\"}],\"edges\":[]}}"

func TestValidationAndAnalysisResponsesMatchTheContract(t *testing.T) {
	handler := NewTopologyHandler()
	w := httptest.NewRecorder()
	handler.Validate(w, httptest.NewRequest("POST", "/api/v1/validate", strings.NewReader(validTopology)))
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
		t.Fatal("successful validation must return errors:[]")
	}

	w = httptest.NewRecorder()
	handler.Analyze(w, httptest.NewRequest("POST", "/api/v1/analyze", strings.NewReader(validTopology)))
	if w.Code != 501 {
		t.Fatal("analysis must not report fake success")
	}
	if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}
