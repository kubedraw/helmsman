package repository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
)

func TestHistorySnapshotsPaginationRollbackAndDeletion(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'history@example.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	history := repo.(ProjectHistoryRepository)
	p := &Project{ID: uuid.NewString(), UserID: user, Name: "Original", Description: "First", Status: "draft", Topology: []byte("{\"nodes\":[],\"edges\":[]}")}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	original, err := history.GetRevision(ctx, p.ID, user, 1)
	if err != nil || original == nil || original.ActorID == nil || *original.ActorID != user || original.CreatedAt.IsZero() {
		t.Fatal(original, err)
	}
	p.Name = "Second"
	p.Description = "Updated"
	if err = repo.Update(p); err != nil {
		t.Fatal(err)
	}
	if err = repo.Update(p); err != nil {
		t.Fatal(err)
	} // no-op must not create another snapshot
	stable, err := history.GetRevision(ctx, p.ID, user, 1)
	if err != nil || stable.Name != "Original" || stable.Description != "First" || string(stable.Topology) != string(original.Topology) {
		t.Fatal("old snapshot mutated", stable, err)
	}
	// A failed transaction must leave neither the project update nor its snapshot.
	tx, err := actorTransaction(ctx, db, user)
	if err != nil {
		t.Fatal(err)
	}
	candidate := *p
	candidate.Name = "Rolled back"
	if err = updateProjectTx(ctx, tx, &candidate, user); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if missing, err := history.GetRevision(ctx, p.ID, user, 3); err != nil || missing != nil {
		t.Fatal("rolled-back snapshot persisted", missing, err)
	}
	// Transaction-local actor attribution must not leak into pooled connections.
	if _, err = db.Exec("UPDATE projects SET description='Direct SQL' WHERE id=$1", p.ID); err != nil {
		t.Fatal(err)
	}
	direct, err := history.GetRevision(ctx, p.ID, user, 3)
	if err != nil || direct.ActorID != nil {
		t.Fatal("actor leaked across transactions", direct, err)
	}
	page, err := history.ListRevisions(ctx, p.ID, user, 0, 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].Revision != 3 || page.Items[1].Revision != 2 || page.NextBefore == nil || *page.NextBefore != 2 {
		t.Fatal(page, err)
	}
	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if err = api.ValidateJSON("ProjectRevisionPage", raw); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE projects SET name='Newer' WHERE id=$1", p.ID); err != nil {
		t.Fatal(err)
	}
	older, err := history.ListRevisions(ctx, p.ID, user, *page.NextBefore, 2)
	if err != nil || len(older.Items) != 1 || older.Items[0].Revision != 1 || older.NextBefore != nil {
		t.Fatal("cursor changed under a new save", older, err)
	}
	current, err := repo.GetByID(p.ID, user)
	if err != nil || current == nil {
		t.Fatal(current, err)
	}
	if err = repo.Delete(p.ID, user, current.Revision); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM project_revisions WHERE project_id=$1", p.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("deleted project retained snapshots", count, err)
	}
}

func TestHistoryUsesCurrentTeamAccessAndRestorePreservesOwnership(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	owner, editor, viewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for i, id := range []string{owner, editor, viewer} {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,$3,$4)", id, []string{"owner@history.test", "editor@history.test", "viewer@history.test"}[i], "hash", []string{"editor", "viewer", "admin"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	groups := &teams.Store{DB: db}
	team, err := groups.Create(ctx, owner, "History team")
	if err != nil {
		t.Fatal(err)
	}
	if err = groups.Change(ctx, team.ID, owner, "editor@history.test", "editor", false); err != nil {
		t.Fatal(err)
	}
	if err = groups.Change(ctx, team.ID, owner, "viewer@history.test", "viewer", false); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	history := repo.(ProjectHistoryRepository)
	p := &Project{ID: uuid.NewString(), UserID: owner, Name: "Personal original", Status: "draft"}
	if err = repo.Create(p); err != nil {
		t.Fatal(err)
	}
	if value, err := history.GetRevision(ctx, p.ID, viewer, 1); err != nil || value != nil {
		t.Fatal("personal history leaked", value, err)
	}
	if _, err = db.Exec("UPDATE projects SET user_id=$2,team_id=$3,name='Shared' WHERE id=$1", p.ID, editor, team.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = history.RestoreRevision(ctx, p.ID, viewer, 1, 2); !errors.Is(err, ErrConflict) {
		t.Fatal("team viewer restored", err)
	}
	restored, err := history.RestoreRevision(ctx, p.ID, editor, 1, 2)
	if err != nil || restored.Name != "Personal original" || restored.Revision != 3 || restored.TeamID == nil || *restored.TeamID != team.ID || restored.UserID != editor {
		t.Fatal("restore changed current access", restored, err)
	}
	snap, err := history.GetRevision(ctx, p.ID, viewer, 3)
	if err != nil || snap.ActorID == nil || *snap.ActorID != editor {
		t.Fatal("shared attribution missing", snap, err)
	}
	if err = groups.Change(ctx, team.ID, owner, "editor@history.test", "editor", true); err != nil {
		t.Fatal(err)
	}
	if value, err := history.GetRevision(ctx, p.ID, editor, 1); err != nil || value != nil {
		t.Fatal("removed member retained history", value, err)
	}
	page, err := history.ListRevisions(ctx, p.ID, editor, 0, 20)
	if err != nil || len(page.Items) != 0 {
		t.Fatal("removed member listed history", page, err)
	}
	if _, err = history.RestoreRevision(ctx, p.ID, editor, 1, 3); !errors.Is(err, ErrConflict) {
		t.Fatal("removed member restored", err)
	}
}

func TestRestoreRacesSaveWithoutChangingPastJobsOrSnapshots(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'race@history.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	history := repo.(ProjectHistoryRepository)
	p := &Project{ID: uuid.NewString(), UserID: user, Name: "Original", Status: "draft", Topology: []byte("{\"nodes\":[],\"edges\":[]}")}
	if err := repo.Create(p); err != nil {
		t.Fatal(err)
	}
	jobStore := &jobs.Store{DB: db}
	job, err := jobStore.Create(ctx, user, p.ID, 1, "simulation", 60)
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Second"
	if err = repo.Update(p); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() { <-start; _, err := history.RestoreRevision(ctx, p.ID, user, 1, 2); results <- err }()
	candidate := *p
	candidate.Name = "Third"
	go func() { <-start; results <- repo.Update(&candidate) }()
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
	current, err := repo.GetByID(p.ID, user)
	if err != nil || current.Revision != 3 || successes != 1 || conflicts != 1 {
		t.Fatal("restore overwrote a concurrent save", current, successes, conflicts, err)
	}
	for revision, name := range map[int64]string{1: "Original", 2: "Second"} {
		snap, err := history.GetRevision(ctx, p.ID, user, revision)
		if err != nil || snap.Name != name {
			t.Fatal("past revision changed", snap, err)
		}
	}
	captured, err := jobStore.Get(ctx, job.ID, user)
	if err != nil || captured.GraphRevision != 1 || string(captured.Topology) != string(job.Topology) || captured.TopologyHash != job.TopologyHash {
		t.Fatal("old job changed", err)
	}
	if _, err = history.RestoreRevision(ctx, p.ID, user, 999, 3); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatal("missing revision accepted", err)
	}
	if _, err = history.RestoreRevision(ctx, p.ID, user, 1, 2); !errors.Is(err, ErrConflict) {
		t.Fatal("stale restore accepted", err)
	}
	// Refuse a legacy/manual graph that does not fit the current public DTO.
	if _, err = db.Exec("UPDATE projects SET topology='{\"nodes\":null,\"edges\":[]}' WHERE id=$1", p.ID); err != nil {
		t.Fatal(err)
	}
	current, err = repo.GetByID(p.ID, user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = history.RestoreRevision(ctx, p.ID, user, current.Revision, current.Revision); !errors.Is(err, ErrInvalidRevision) {
		t.Fatal("incompatible saved graph accepted", err)
	}
}
