package teams

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"testing"
)

func TestMembershipPermissionsAndRevocation(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
	emails := []string{"owner@team.test", "admin@team.test", "editor@team.test", "viewer@team.test"}
	for i, id := range ids {
		if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,$2,'hash',$3)", id, emails[i], []string{"editor", "viewer", "viewer", "viewer"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	s := &Store{DB: db}
	team, err := s.Create(ctx, ids[0], "Test team")
	if err != nil {
		t.Fatal(err)
	}
	for i, role := range []string{"admin", "editor", "viewer"} {
		if err = s.Change(ctx, team.ID, ids[0], emails[i+1], role, false); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Change(ctx, team.ID, ids[1], emails[3], "admin", false); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin escalated", err)
	}
	if err = s.Change(ctx, team.ID, ids[1], emails[0], "viewer", false); !errors.Is(err, ErrForbidden) {
		t.Fatal("owner demoted", err)
	}
	if err = s.Change(ctx, team.ID, ids[2], emails[3], "editor", false); !errors.Is(err, ErrForbidden) {
		t.Fatal("editor managed members", err)
	}
	if _, err = s.Members(ctx, team.ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign members visible", err)
	}
	project := uuid.NewString()
	if _, err = db.Exec("INSERT INTO projects(id,name,user_id,team_id,topology) VALUES($1,'team project',$2,$3,$4)", project, ids[0], team.ID, "{\"nodes\":[],\"edges\":[]}"); err != nil {
		t.Fatal(err)
	}
	queue := &jobs.Store{DB: db}
	run, err := queue.Create(ctx, ids[2], project, 1, "simulation", 60)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = queue.Create(ctx, ids[3], project, 1, "simulation", 60); !errors.Is(err, jobs.ErrNotFound) {
		t.Fatal("viewer started a job", err)
	}
	if _, err = queue.Get(ctx, run.ID, ids[3]); err != nil {
		t.Fatal("viewer cannot read team run", err)
	}
	if err = s.Change(ctx, team.ID, ids[0], emails[2], "editor", true); err != nil {
		t.Fatal(err)
	}
	if _, err = queue.Get(ctx, run.ID, ids[2]); !errors.Is(err, jobs.ErrNotFound) {
		t.Fatal("removed creator kept access", err)
	}
	after, err := queue.Get(ctx, run.ID, ids[0])
	if err != nil || after.Status != "cancelled" || !after.CancelRequested {
		t.Fatal("revocation did not cancel", after, err)
	}
	if err = s.Change(ctx, team.ID, ids[0], emails[0], "owner", true); !errors.Is(err, ErrForbidden) {
		t.Fatal("owner removed", err)
	}
}
