package handler

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/storage/repository"
)

type emptyProjects struct{ *fakeProjects }

func (p *emptyProjects) List(string) ([]repository.Project, error) { return nil, nil }

func TestProjectListReturnsAnEmptyArray(t *testing.T) {
	endpoint := NewProjectHandler(&emptyProjects{&fakeProjects{}}).Routes(projectConfig())
	w := request(t, endpoint, "GET", "/api/v1/projects", "", uuid.NewString(), "viewer")
	if w.Code != 200 || w.Body.String() != "[]\n" {
		t.Fatalf("nil list was not normalized: %s", w.Body.String())
	}
}

func TestProjectDTOUpdateCanClearDescriptionAndTopology(t *testing.T) {
	owner, id := uuid.NewString(), uuid.NewString()
	repo := &fakeProjects{project: &repository.Project{Revision: 1, ID: id, UserID: owner, Name: "name", Description: "description", Topology: json.RawMessage("{\"nodes\":[],\"edges\":[]}")}}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	w := request(t, endpoint, "PUT", "/api/v1/projects/"+id, "{\"description\":\"\",\"topology\":null,\"expected_revision\":1}", owner, "editor")
	if w.Code != 200 || repo.project.Description != "" || string(repo.project.Topology) != "null" || repo.project.Name != "name" {
		t.Fatalf("update lost field presence: %d %s", w.Code, w.Body.String())
	}
	if err := api.ValidateJSON("Project", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}

func TestStoredTopologyUsesTheSameSchemaAsValidation(t *testing.T) {
	repo := &fakeProjects{}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	owner := uuid.NewString()
	for _, body := range []string{
		"{\"name\":null}",
		"{\"name\":\"project\",\"topology\":{\"nodes\":[]}}",
		"{\"name\":\"project\",\"topology\":{\"nodes\":null,\"edges\":[]}}",
		"{\"name\":\"project\",\"topology\":{\"nodes\":[{\"id\":\"n\",\"name\":\"node\",\"type\":\"unsupported\"}],\"edges\":[]}}",
	} {
		w := request(t, endpoint, "POST", "/api/v1/projects", body, owner, "editor")
		if w.Code != 400 || repo.creates != 0 {
			t.Fatalf("invalid topology stored: %d %s", w.Code, w.Body.String())
		}
		if err := api.ValidateJSON("ErrorResponse", w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	w := request(t, endpoint, "POST", "/api/v1/projects", "{\"name\":\"project\",\"topology\":{\"nodes\":[],\"edges\":[]}}", owner, "editor")
	if w.Code != 201 || repo.creates != 1 {
		t.Fatalf("valid DTO rejected: %s", w.Body.String())
	}
	if err := api.ValidateJSON("Project", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}
