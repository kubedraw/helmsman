package handler

import (
	"github.com/kubedraw/helmsman/backend/shared/authtest"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/storage/repository"
)

type fakeProjects struct {
	project                   *repository.Project
	requestedOwner            string
	creates, updates, deletes int
	updateErr                 error
	deleteErr                 error
	deletedRevision           int64
}

func (f *fakeProjects) Create(p *repository.Project) error {
	f.creates++
	p.Revision = 1
	f.project = p
	return nil
}
func (f *fakeProjects) GetByID(id, owner string) (*repository.Project, error) {
	f.requestedOwner = owner
	if f.project == nil || f.project.ID != id {
		return nil, nil
	}
	copy := *f.project
	// Deliberately return a foreign record: the handler must also check ownership.
	return &copy, nil
}
func (f *fakeProjects) List(owner string) ([]repository.Project, error) {
	f.requestedOwner = owner
	return []repository.Project{}, nil
}
func (f *fakeProjects) Update(p *repository.Project) error {
	f.updates++
	if f.updateErr != nil {
		return f.updateErr
	}
	p.Revision++
	f.project = p
	return nil
}
func (f *fakeProjects) Delete(id, owner string, revision int64) error {
	f.deletedRevision = revision
	f.deletes++
	f.requestedOwner = owner
	return f.deleteErr
}

const testSecret = "test-only-secret-012345678901234567890123456789"

func projectConfig() *config.Config {
	return &config.Config{JWTSecret: testSecret, JWTIssuer: "auth", JWTAudience: "helmsman"}
}
func request(t *testing.T, endpoint http.Handler, method, path, body, user, role string) *httptest.ResponseRecorder {
	authtest.SessionResolver(t, testSecret, "auth", "helmsman")
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		token, err := auth.IssueToken(testSecret, "auth", "helmsman", user, "u@example.com", role, time.Hour, 1)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, r)
	return w
}

func TestProjectOwnershipOnEveryOperation(t *testing.T) {
	owner, other, id := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, role := range []string{"editor", "admin"} {
		for _, method := range []string{"GET", "PUT", "DELETE"} {
			t.Run(role+method, func(t *testing.T) {
				repo := &fakeProjects{project: &repository.Project{Revision: 1, ID: id, UserID: owner, Name: "private"}}
				endpoint := NewProjectHandler(repo).Routes(projectConfig())
				foreign := request(t, endpoint, method, "/api/v1/projects/"+id, `{"name":"changed","expected_revision":1}`, other, role)
				missing := request(t, endpoint, method, "/api/v1/projects/"+uuid.NewString(), `{"name":"changed","expected_revision":1}`, other, role)
				if foreign.Code != 404 || missing.Code != 404 || repo.requestedOwner != other || repo.updates != 0 || repo.deletes != 0 {
					t.Fatalf("foreign status=%d missing=%d repo=%+v", foreign.Code, missing.Code, repo)
				}
				path := "/api/v1/projects/" + id
				if method == "DELETE" {
					path += "?expected_revision=1"
				}
				own := request(t, endpoint, method, path, `{"name":"changed","expected_revision":1}`, owner, role)
				want := 200
				if method == "DELETE" {
					want = 204
				}
				if own.Code != want || repo.requestedOwner != owner {
					t.Fatalf("owner status=%d want=%d", own.Code, want)
				}
			})
		}
	}
}

func TestViewerReadAndNoWrites(t *testing.T) {
	owner, id := uuid.NewString(), uuid.NewString()
	repo := &fakeProjects{project: &repository.Project{Revision: 1, ID: id, UserID: owner, Name: "private"}}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	for _, path := range []string{"/api/v1/projects", "/api/v1/projects/" + id} {
		w := request(t, endpoint, "GET", path, "", owner, "viewer")
		if w.Code != 200 || repo.requestedOwner != owner {
			t.Fatalf("read status=%d", w.Code)
		}
	}
	for _, tc := range []struct{ method, path string }{{"POST", "/api/v1/projects"}, {"PUT", "/api/v1/projects/" + id}, {"DELETE", "/api/v1/projects/" + id}} {
		body := `{"name":"changed"}`
		if tc.method == "PUT" {
			body = `{"name":"changed","expected_revision":1}`
		}
		w := request(t, endpoint, tc.method, tc.path, body, owner, "viewer")
		if w.Code != 403 {
			t.Fatalf("%s status=%d", tc.method, w.Code)
		}
	}
	if repo.creates+repo.updates+repo.deletes != 0 {
		t.Fatal("viewer wrote to repository")
	}
	if w := request(t, endpoint, "GET", "/api/v1/projects", "", "", ""); w.Code != 401 {
		t.Fatal("unauthenticated access accepted")
	}
}

func TestCreateUsesTokenOwnerAndRejectsOwnerInjection(t *testing.T) {
	owner := uuid.NewString()
	repo := &fakeProjects{}
	endpoint := NewProjectHandler(repo).Routes(projectConfig())
	for _, body := range []string{`{"name":"x","user_id":"all"}`, `{"name":"x","role":"admin"}`, `{"name":"x"}{}`, `{"name":"  "}`} {
		if w := request(t, endpoint, "POST", "/api/v1/projects", body, owner, "editor"); w.Code != 400 {
			t.Fatalf("injected/invalid body accepted: %d", w.Code)
		}
	}
	w := request(t, endpoint, "POST", "/api/v1/projects", `{"name":"  project  "}`, owner, "editor")
	if w.Code != 201 || repo.project.UserID != owner || repo.project.Name != "project" {
		t.Fatalf("status=%d project=%+v", w.Code, repo.project)
	}
	w = request(t, endpoint, "GET", "/api/v1/projects/all", "", owner, "editor")
	if w.Code != 400 {
		t.Fatal("invalid project UUID accepted")
	}
}
