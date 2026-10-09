package handler

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
)

func TestProjectEditorLayoutIsPersistedWithTheSharedDTO(t *testing.T) {
	label := "Display name"
	graph := api.Topology{
		Nodes:    []api.Node{{ID: "worker", Type: api.NodeTypeWorker, Name: "worker-01", Label: &label, Position: &api.Point{X: -123.5, Y: 456.25}, Properties: map[string]string{"cpu": "4"}}},
		Edges:    []api.Edge{},
		Viewport: &api.Viewport{X: 20, Y: -30, Zoom: 1.25},
	}
	topology, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(api.CreateProjectRequest{Name: "layout", Topology: topology})
	if err != nil {
		t.Fatal(err)
	}
	repo := &fakeProjects{}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	w := request(t, endpoint, "POST", "/api/v1/projects", string(body), uuid.NewString(), "editor")
	if w.Code != 201 || string(repo.project.Topology) != string(topology) {
		t.Fatalf("editor layout lost: %d %s", w.Code, w.Body.String())
	}
	if err := api.ValidateJSON("Project", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	var saved api.Project
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	var restored api.Topology
	if err := json.Unmarshal(saved.Topology, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Nodes[0].Position.X != -123.5 || *restored.Nodes[0].Label != label || restored.Viewport.Zoom != 1.25 {
		t.Fatal("project response dropped graph layout")
	}
}

func TestInvalidEditorLayoutNeverReachesRepository(t *testing.T) {
	repo := &fakeProjects{}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	owner := uuid.NewString()
	for _, layout := range []map[string]interface{}{
		{"viewport": map[string]interface{}{"x": 0, "y": 0, "zoom": 0}},
		{"viewport": map[string]interface{}{"x": 0, "y": 0}},
		{"nodes": []interface{}{map[string]interface{}{"id": "n", "name": "n", "type": "worker", "position": map[string]interface{}{"x": 0}}}},
		{"nodes": []interface{}{map[string]interface{}{"id": "n", "name": "n", "type": "worker", "position": map[string]interface{}{"x": 1000001, "y": 0}}}},
	} {
		topology := map[string]interface{}{"nodes": []interface{}{}, "edges": []interface{}{}}
		for key, value := range layout {
			topology[key] = value
		}
		body, err := json.Marshal(map[string]interface{}{"name": "layout", "topology": topology})
		if err != nil {
			t.Fatal(err)
		}
		w := request(t, endpoint, "POST", "/api/v1/projects", string(body), owner, "editor")
		if w.Code != 400 || repo.creates != 0 {
			t.Fatalf("invalid layout stored: %d", w.Code)
		}
		if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
}
