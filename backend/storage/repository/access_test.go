package repository

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"testing"
)

func TestProjectTeamRolesStaleRevisionsAndPersonalIsolation(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	owner, editor, viewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for i, id := range []string{owner, editor, viewer} {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash',$3)", id, []string{"owner@p.test", "editor@p.test", "viewer@p.test"}[i], []string{"editor", "viewer", "admin"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	groups := &teams.Store{DB: db}
	team, err := groups.Create(ctx, owner, "Team")
	if err != nil {
		t.Fatal(err)
	}
	if err = groups.Change(ctx, team.ID, owner, "editor@p.test", "editor", false); err != nil {
		t.Fatal(err)
	}
	if err = groups.Change(ctx, team.ID, owner, "viewer@p.test", "viewer", false); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectRepository(db)
	p := &Project{ID: uuid.NewString(), UserID: editor, TeamID: &team.ID, Name: "Shared", Status: "draft", Topology: []byte("{\"nodes\":[],\"edges\":[]}")}
	if err = repo.Create(p); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetByID(p.ID, viewer)
	if err != nil || got == nil || got.AccessRole != "viewer" {
		t.Fatal(got, err)
	}
	access := repo.(AccessRepository)
	got.Name = "forbidden"
	if err = access.UpdateAs(got, viewer); !errors.Is(err, ErrConflict) {
		t.Fatal("global admin bypassed team viewer", err)
	}
	editable, err := repo.GetByID(p.ID, editor)
	if err != nil {
		t.Fatal(err)
	}
	stale := *editable
	editable.Topology = []byte("{\"nodes\":[{\"id\":\"new\"}],\"edges\":[]}")
	if err = access.UpdateAs(editable, editor); err != nil {
		t.Fatal(err)
	}
	if err = access.UpdateAs(&stale, editor); !errors.Is(err, ErrConflict) {
		t.Fatal("stale graph overwritten", err)
	}
	if err = groups.Change(ctx, team.ID, owner, "editor@p.test", "editor", true); err != nil {
		t.Fatal(err)
	}
	if own, err := repo.GetByID(p.ID, editor); err != nil || own != nil {
		t.Fatal("removed creator retained project", own, err)
	}
	if err = access.DeleteAs(p.ID, editor, editable.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("revoked delete accepted", err)
	}
	if err = access.DeleteAs(p.ID, viewer, editable.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("team viewer deleted project", err)
	}
	if err = access.UpdateAs(editable, editor); !errors.Is(err, ErrConflict) {
		t.Fatal("revoked write accepted", err)
	}
	private := &Project{ID: uuid.NewString(), UserID: owner, Name: "Personal", Status: "draft"}
	if err = repo.Create(private); err != nil {
		t.Fatal(err)
	}
	if other, err := repo.GetByID(private.ID, viewer); err != nil || other != nil {
		t.Fatal("personal project leaked", other, err)
	}
	if err = repo.Create(&Project{ID: uuid.NewString(), UserID: editor, Name: "No personal grant", Status: "draft"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("team editor gained personal write", err)
	}
}
