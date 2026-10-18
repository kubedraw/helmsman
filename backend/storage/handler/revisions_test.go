package handler

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/storage/repository"
)

func TestProjectUpdateRequiresLoadedRevision(t *testing.T) {
	owner, id := uuid.NewString(), uuid.NewString()
	repo := &fakeProjects{project: &repository.Project{ID: id, UserID: owner, Name: "server", Revision: 4}}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	for _, body := range []string{
		`{"name":"overwrite"}`,
		`{"name":"overwrite","expected_revision":null}`,
		`{"name":"overwrite","expected_revision":0}`,
		`{"name":"overwrite","expected_revision":-1}`,
		`{"name":"overwrite","expected_revision":"4"}`,
	} {
		w := request(t, endpoint, "PUT", "/api/v1/projects/"+id, body, owner, "editor")
		if w.Code != 400 || repo.updates != 0 || repo.project.Name != "server" {
			t.Fatalf("missing/invalid precondition accepted: %d %s", w.Code, w.Body.String())
		}
	}
	w := request(t, endpoint, "PUT", "/api/v1/projects/"+id, `{"name":"stale","expected_revision":3}`, owner, "editor")
	if w.Code != 409 || repo.updates != 0 || repo.project.Name != "server" {
		t.Fatalf("stale update accepted: %d %s", w.Code, w.Body.String())
	}
	var failure api.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || failure.Error.Code != api.Conflict || failure.RequestID == "" {
		t.Fatal("invalid conflict response", err)
	}
	// The read may have been current before another writer committed.
	repo.updateErr = repository.ErrConflict
	w = request(t, endpoint, "PUT", "/api/v1/projects/"+id, `{"name":"raced","expected_revision":4}`, owner, "editor")
	if w.Code != 409 || repo.updates != 1 || repo.project.Name != "server" {
		t.Fatalf("repository conflict lost: %d %s", w.Code, w.Body.String())
	}
	repo.updateErr = nil
	w = request(t, endpoint, "PUT", "/api/v1/projects/"+id, `{"name":"fresh","expected_revision":4}`, owner, "editor")
	if w.Code != 200 || repo.project.Name != "fresh" || repo.project.Revision != 5 {
		t.Fatalf("fresh update rejected: %d %s", w.Code, w.Body.String())
	}
}

func TestProjectDeleteRequiresConfirmedRevision(t *testing.T) {
	owner, id := uuid.NewString(), uuid.NewString()
	repo := &fakeProjects{project: &repository.Project{ID: id, UserID: owner, Name: "server", Revision: 4}}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	base := "/api/v1/projects/" + id
	for _, query := range []string{"", "?expected_revision=", "?expected_revision=0", "?expected_revision=-1", "?expected_revision=null", "?expected_revision=4.0", "?expected_revision=9223372036854775808", "?expected_revision=4&expected_revision=4"} {
		w := request(t, endpoint, "DELETE", base+query, "", owner, "editor")
		if w.Code != 400 || repo.deletes != 0 {
			t.Fatalf("invalid precondition %q: %d", query, w.Code)
		}
	}
	w := request(t, endpoint, "DELETE", base+"?expected_revision=3", "", owner, "editor")
	if w.Code != 409 || repo.deletes != 0 {
		t.Fatalf("stale delete: %d", w.Code)
	}
	var failure api.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || failure.Error.Code != api.Conflict || failure.RequestID == "" {
		t.Fatal("invalid conflict response", err)
	}
	repo.deleteErr = repository.ErrConflict
	w = request(t, endpoint, "DELETE", base+"?expected_revision=4", "", owner, "editor")
	if w.Code != 409 || repo.deletes != 1 || repo.deletedRevision != 4 {
		t.Fatalf("racing delete: %d", w.Code)
	}
	repo.deleteErr = nil
	w = request(t, endpoint, "DELETE", base+"?expected_revision=4", "", owner, "editor")
	if w.Code != 204 || w.Body.Len() != 0 || repo.deletes != 2 {
		t.Fatalf("fresh delete: %d", w.Code)
	}
}
