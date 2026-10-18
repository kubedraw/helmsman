package bundles

import (
	"bytes"
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"testing"
)

func TestStoredPackagesRemainExactAcrossProjectChangesAndRestore(t *testing.T) {
	db := testutil.Database(t)
	store := &Store{DB: db}
	ctx := context.Background()
	owner, foreign, project := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for i, id := range []string{owner, foreign} {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash','editor')", id, []string{"owner@bundle.test", "other@bundle.test"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO projects(id,user_id,name,topology) VALUES($1,$2,'Original',$3)", project, owner, fixture(t)); err != nil {
		t.Fatal(err)
	}
	meta, issues, err := store.Create(ctx, project, owner, 1)
	if err != nil || len(issues) > 0 {
		t.Fatal(issues, err)
	}
	got, first, err := store.Download(ctx, meta.ID, owner)
	if err != nil || got.Sha256 != meta.Sha256 || got.Revision != 1 || checksum(first) != meta.Sha256 || got.Size != int64(len(first)) {
		t.Fatal(got, err)
	}
	if _, err = db.Exec("UPDATE projects SET name='Edited',topology='{\"nodes\":[],\"edges\":[]}' WHERE id=$1", project); err != nil {
		t.Fatal(err)
	}
	// Reopen through another store: a download must never call generation on the now-invalid graph.
	reopened := &Store{DB: db}
	_, second, err := reopened.Download(ctx, meta.ID, owner)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("persisted bytes changed", err)
	}
	if _, _, err = store.Create(ctx, project, owner, 2); !errors.Is(err, ErrValidation) {
		t.Fatal("invalid revision generated", err)
	}
	historic, _, err := store.Create(ctx, project, owner, 1)
	if err != nil || historic.ProjectName != "Original" || historic.Revision != 1 {
		t.Fatal("historical source changed", historic, err)
	}
	if _, _, err = store.Create(ctx, project, owner, 999); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	for _, id := range []string{foreign} {
		if _, err := store.Get(ctx, meta.ID, id); !errors.Is(err, ErrNotFound) {
			t.Fatal("foreign metadata disclosed", err)
		}
		if _, _, err := store.Download(ctx, meta.ID, id); !errors.Is(err, ErrNotFound) {
			t.Fatal("foreign bytes disclosed", err)
		}
		if err := store.Delete(ctx, meta.ID, id); !errors.Is(err, ErrNotFound) {
			t.Fatal("foreign deletion accepted", err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err = store.Create(cancelled, project, owner, 1); err == nil {
		t.Fatal("cancelled creation succeeded")
	}
	if _, err = db.Exec("UPDATE project_bundles SET archive=set_byte(archive,0,0) WHERE id=$1", meta.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.Download(ctx, meta.ID, owner); err == nil {
		t.Fatal("corrupt persisted archive accepted")
	}
	if err = store.Delete(ctx, meta.ID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Get(ctx, meta.ID, owner); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted metadata retained", err)
	}
	if _, err = db.Exec("DELETE FROM projects WHERE id=$1", project); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM project_bundles").Scan(&count); err != nil || count != 0 {
		t.Fatal("project deletion retained packages", err)
	}
}
func TestPackageTeamRolesRevocationAndConcurrentQuota(t *testing.T) {
	db := testutil.Database(t)
	store := &Store{DB: db}
	ctx := context.Background()
	owner, editor, viewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for i, id := range []string{owner, editor, viewer} {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash',$3)", id, []string{"owner@team.bundle", "editor@team.bundle", "viewer@team.bundle"}[i], []string{"editor", "viewer", "admin"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	groups := &teams.Store{DB: db}
	team, err := groups.Create(ctx, owner, "Packages")
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range []struct{ email, role string }{{"editor@team.bundle", "editor"}, {"viewer@team.bundle", "viewer"}} {
		if err = groups.Change(ctx, team.ID, owner, member.email, member.role, false); err != nil {
			t.Fatal(err)
		}
	}
	project := uuid.NewString()
	if _, err = db.Exec("INSERT INTO projects(id,user_id,team_id,name,topology) VALUES($1,$2,$3,'Shared',$4)", project, owner, team.ID, fixture(t)); err != nil {
		t.Fatal(err)
	}
	meta, _, err := store.Create(ctx, project, editor, 1)
	if err != nil {
		t.Fatal("team editor denied", err)
	}
	if _, err = store.Get(ctx, meta.ID, viewer); err != nil {
		t.Fatal("team viewer denied read", err)
	}
	if _, _, err = store.Create(ctx, project, viewer, 1); !errors.Is(err, ErrForbidden) {
		t.Fatal("global admin bypassed team viewer", err)
	}
	if err = store.Delete(ctx, meta.ID, viewer); !errors.Is(err, ErrForbidden) {
		t.Fatal("viewer deleted package", err)
	}
	if err = groups.Change(ctx, team.ID, owner, "editor@team.bundle", "editor", true); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.Download(ctx, meta.ID, editor); !errors.Is(err, ErrNotFound) {
		t.Fatal("removed member retained package", err)
	}
	// Fill to 49 without repeated generation; the final free slot must have only one winner.
	if _, err = db.Exec("INSERT INTO project_bundles SELECT gen_random_uuid(),project_id,revision,project_name,created_by,created_at,topology_hash,catalog_revision,bundle_version,sha256,size,file_count,archive FROM project_bundles CROSS JOIN generate_series(1,48) WHERE id=$1", meta.ID); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { <-start; _, _, err := store.Create(ctx, project, owner, 1); results <- err }()
	}
	close(start)
	ok, quota := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			ok++
		} else if errors.Is(err, ErrQuota) {
			quota++
		} else {
			t.Fatal(err)
		}
	}
	list, err := store.List(ctx, project, owner)
	if err != nil || len(list) != 50 || ok != 1 || quota != 1 {
		t.Fatal("quota race", len(list), ok, quota, err)
	}
	if err = store.Delete(ctx, meta.ID, owner); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.Create(ctx, project, owner, 1); err != nil {
		t.Fatal("delete did not free capacity", err)
	}
}
