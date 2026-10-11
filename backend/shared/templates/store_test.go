package templates

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"sync"
	"testing"
)

func TestTemplateLifecycleAccessAndConcurrentRevision(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password) VALUES($1,'template@example.test','hash')", user); err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db}
	req := api.SaveTemplateRequest{Name: "Saved", Topology: []byte("{\"nodes\":[],\"edges\":[],\"viewport\":{\"x\":1,\"y\":2,\"zoom\":1}}")}
	created, err := s.Save(ctx, "", user, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, created.ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign template exposed", err)
	}
	list, err := s.List(ctx, user)
	if err != nil || len(list) != 1 || len(list[0].Topology) != 0 {
		t.Fatal("list must contain metadata", list, err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	revision := int64(1)
	req.ExpectedRevision = &revision
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.Save(ctx, created.ID, user, req); results <- err }()
	}
	wg.Wait()
	close(results)
	ok, conflicts := 0, 0
	for err := range results {
		if err == nil {
			ok++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if ok != 1 || conflicts != 1 {
		t.Fatal(ok, conflicts)
	}
	var versions int
	if err = db.QueryRow("SELECT count(*) FROM template_versions WHERE template_id=$1", created.ID).Scan(&versions); err != nil || versions != 2 {
		t.Fatal(versions, err)
	}
	if err = s.Delete(ctx, created.ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign deletion", err)
	}
	if err = s.Delete(ctx, created.ID, user); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, created.ID, user); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
