package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
)

func TestProjectMetadataAndGraphAdvanceRevisionWithoutLosingEdits(t *testing.T) {
	db := testutil.Database(t)
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'revisions@example.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	p := &Project{ID: uuid.NewString(), UserID: user, Name: "Original", Status: "draft"}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Project){
		func(p *Project) { p.Name = "Renamed" },
		func(p *Project) { p.Description = "New description" },
		func(p *Project) { p.Topology = []byte(`{"nodes":[],"edges":[]}`) },
		func(p *Project) { p.Status = "planned" },
	} {
		stale := *p
		before := p.Revision
		change(p)
		if err := repo.Update(p); err != nil || p.Revision != before+1 {
			t.Fatal("change did not advance revision", p.Revision, err)
		}
		stale.Name = "Stale overwrite"
		if err := repo.Update(&stale); !errors.Is(err, ErrConflict) {
			t.Fatal("stale edit accepted", err)
		}
		got, err := repo.GetByID(p.ID, user)
		if err != nil || got.Name != p.Name || got.Description != p.Description || got.Status != p.Status || got.Revision != p.Revision {
			t.Fatal("saved edit was lost", got, err)
		}
	}
	before := p.Revision
	if err := repo.Update(p); err != nil || p.Revision != before {
		t.Fatal("no-op changed revision", err)
	}
	if _, err := db.Exec("UPDATE projects SET updated_at=now(),revision=1 WHERE id=$1", p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetByID(p.ID, user)
	if err != nil || got.Revision != before {
		t.Fatal("timestamp update reset revision", got, err)
	}
}

func TestConcurrentProjectSavesHaveOneWinner(t *testing.T) {
	db := testutil.Database(t)
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'concurrent@example.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	p := &Project{ID: uuid.NewString(), UserID: user, Name: "Original", Status: "draft"}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, name := range []string{"First tab", "Second tab"} {
		candidate := *p
		candidate.Name = name
		go func() { <-start; results <- repo.Update(&candidate) }()
	}
	close(start)
	successes, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			successes++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	got, err := repo.GetByID(p.ID, user)
	if err != nil || successes != 1 || conflicts != 1 || got.Revision != 2 || (got.Name != "First tab" && got.Name != "Second tab") {
		t.Fatalf("lost concurrent edit: success=%d conflict=%d project=%+v err=%v", successes, conflicts, got, err)
	}
}

func TestDeleteRejectsStaleRevisionAndPreservesHistory(t *testing.T) {
	db := testutil.Database(t)
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'delete@example.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	p := &Project{ID: uuid.NewString(), UserID: user, Name: "Original", Status: "draft"}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	p.Name = "Someone else's edit"
	if err := repo.Update(p); err != nil {
		t.Fatal(err)
	}
	for _, revision := range []int64{0, -1, 1} {
		if err := repo.Delete(p.ID, user, revision); !errors.Is(err, ErrConflict) {
			t.Fatal("stale delete accepted", revision, err)
		}
	}
	if err := repo.Delete(p.ID, uuid.NewString(), p.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign delete accepted", err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM project_revisions WHERE project_id=$1", p.ID).Scan(&count); err != nil || count != 2 {
		t.Fatal("history lost", count, err)
	}
	if got, err := repo.GetByID(p.ID, user); err != nil || got == nil || got.Name != p.Name {
		t.Fatal("current edit lost", got, err)
	}
	if err := repo.Delete(p.ID, user, p.Revision); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM project_revisions WHERE project_id=$1", p.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("history not deleted", count, err)
	}
}

// A job creator holds the project row before inserting a job. A DELETE that
// starts meanwhile must check jobs using a snapshot taken after that commit.
func TestDeleteWaitsForJobCreationAndRejectsTheNewActiveJob(t *testing.T) {
	db := testutil.Database(t)
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'job-delete@example.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	p := &Project{ID: uuid.NewString(), UserID: user, Name: "Locked", Status: "draft"}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec("SELECT id FROM projects WHERE id=$1 FOR UPDATE", p.ID); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 1)
	go func() { results <- repo.Delete(p.ID, user, p.Revision) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid WHERE l.relation='projects'::regclass AND a.wait_event_type='Lock' AND a.pid<>pg_backend_pid())").Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("delete did not wait on the project lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	job := uuid.NewString()
	if _, err = tx.Exec(`INSERT INTO jobs(id,project_id,user_id,mode,status,graph_revision,topology,topology_hash,timeout_seconds) VALUES($1,$2,$3,'simulation','queued',1,'{"nodes":[],"edges":[]}',repeat('a',64),60)`, job, p.ID, user); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-results:
		if !errors.Is(err, ErrConflict) {
			t.Fatal("active job project deleted", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete stayed blocked after commit")
	}
	if got, err := repo.GetByID(p.ID, user); err != nil || got == nil {
		t.Fatal("project lost", err)
	}
	if _, err = db.Exec("UPDATE jobs SET status='succeeded' WHERE id=$1", job); err != nil {
		t.Fatal(err)
	}
	if err = repo.Delete(p.ID, user, p.Revision); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM jobs WHERE id=$1", job).Scan(&count); err != nil || count != 1 {
		t.Fatal("completed job history lost", count, err)
	}
}
