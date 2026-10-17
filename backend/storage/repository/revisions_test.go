package repository

import (
	"errors"
	"testing"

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
