package handler

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"github.com/kubedraw/helmsman/backend/storage/repository"
)

func TestProjectHistoryHTTPAccessValidationAndRestore(t *testing.T) {
	db := testutil.Database(t)
	owner, other := uuid.NewString(), uuid.NewString()
	for i, user := range []string{owner, other} {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash','editor')", user, []string{"owner@http.test", "other@http.test"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewProjectRepository(db)
	p := &repository.Project{ID: uuid.NewString(), UserID: owner, Name: "First", Status: "draft"}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	p.Name = "Second"
	if err := repo.Update(p); err != nil {
		t.Fatal(err)
	}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	base := "/api/v1/projects/" + p.ID + "/revisions"
	for _, path := range []string{base, base + "/1"} {
		w := request(t, endpoint, "GET", path, "", owner, "viewer")
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("viewer cannot read history", w.Code, w.Body.String())
		}
		schema := "ProjectRevision"
		if path == base {
			schema = "ProjectRevisionPage"
		}
		if err := api.ValidateJSON(schema, w.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
		for _, user := range []string{other} {
			if w := request(t, endpoint, "GET", path, "", user, "admin"); w.Code != 404 {
				t.Fatal("foreign history disclosed", w.Code)
			}
		}
	}
	for _, query := range []string{"?before=0", "?before=bad", "?before=1&before=2", "?limit=101", "?limit=-1", "?limit=", "?unexpected=1"} {
		if w := request(t, endpoint, "GET", base+query, "", owner, "editor"); w.Code != 400 {
			t.Fatal("invalid page accepted", query, w.Code)
		}
	}
	for _, revision := range []string{"0", "-1", "x", "9223372036854775808"} {
		if w := request(t, endpoint, "GET", base+"/"+revision, "", owner, "editor"); w.Code != 400 {
			t.Fatal("invalid revision accepted", revision, w.Code)
		}
	}
	if w := request(t, endpoint, "GET", base+"/99", "", owner, "viewer"); w.Code != 404 {
		t.Fatal("missing revision found")
	}
	if w := request(t, endpoint, "POST", base+"/1/restore", "{\"expected_revision\":2}", owner, "viewer"); w.Code != 403 {
		t.Fatal("viewer restored")
	}
	for _, body := range []string{"{}", "{\"expected_revision\":0}", "{\"expected_revision\":null}", "{\"expected_revision\":2,\"user_id\":\"injected\"}"} {
		if w := request(t, endpoint, "POST", base+"/1/restore", body, owner, "editor"); w.Code != 400 {
			t.Fatal("invalid restore body accepted", w.Code)
		}
	}
	if w := request(t, endpoint, "POST", base+"/1/restore", "{\"expected_revision\":1}", owner, "editor"); w.Code != 409 {
		t.Fatal("stale restore accepted")
	}
	w := request(t, endpoint, "POST", base+"/1/restore", "{\"expected_revision\":2}", owner, "editor")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var restored api.Project
	if err := json.Unmarshal(w.Body.Bytes(), &restored); err != nil || restored.Revision != 3 || restored.Name != "First" {
		t.Fatal("restore response lost revision", restored, err)
	}
	if err := api.ValidateJSON("Project", w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}
