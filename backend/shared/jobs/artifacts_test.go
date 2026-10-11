package jobs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"testing"
)

func TestArtifactsSurviveRestartAndRejectForeignIDs(t *testing.T) {
	s, user, p := testStore(t)
	ctx := context.Background()
	j, err := s.Create(ctx, user, p, 1, "simulation", 60)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(ctx, "simulation")
	if err != nil {
		t.Fatal(err)
	}
	body := "echo Привет\n"
	result := Result{Bundle: api.GenerateResponse{Artifacts: []api.Artifact{{Path: "hosts/cp/prepare.sh", Content: body, Sha256: fmt.Sprintf("%x", sha256.Sum256([]byte(body))), Mode: "0700", Kind: api.ArtifactKind("script")}}}}
	if err = s.SaveResult(ctx, c, result); err != nil {
		t.Fatal(err)
	}
	restarted := &Store{DB: s.DB}
	items, err := restarted.Artifacts(ctx, j.ID, user)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	name, actual, err := restarted.Artifact(ctx, items[0].ID, user)
	if err != nil || name != "hosts/cp/prepare.sh" || string(actual) != body {
		t.Fatal(name, string(actual), err)
	}
	if _, _, err = restarted.Artifact(ctx, items[0].ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign artifact leaked", err)
	}
	if _, err = restarted.Result(ctx, j.ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign result leaked", err)
	}
	if err = s.Finish(ctx, c, "cancelled", "cancelled", ""); err != nil {
		t.Fatal(err)
	}
	stored, err := restarted.Result(ctx, j.ID, user)
	if err != nil || stored.Bundle.Artifacts[0].Content != body {
		t.Fatal("result lost", err)
	}
}
func TestBadChecksumAndStaleWorkerCannotSaveArtifacts(t *testing.T) {
	s, user, p := testStore(t)
	ctx := context.Background()
	j, err := s.Create(ctx, user, p, 1, "simulation", 60)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(ctx, "simulation")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveResult(ctx, c, Result{Bundle: api.GenerateResponse{Artifacts: []api.Artifact{{Content: "changed", Sha256: "wrong"}}}}); err == nil {
		t.Fatal("bad checksum accepted")
	}
	if err = s.Finish(ctx, c, "failed", "failed", ""); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveResult(ctx, c, Result{}); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("stale result accepted", err)
	}
	items, err := s.Artifacts(ctx, j.ID, user)
	if err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}
