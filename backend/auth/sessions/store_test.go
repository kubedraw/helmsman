package sessions

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"sync"
	"testing"
	"time"
)

func TestConcurrentSessionQuotaAndAccountVersion(t *testing.T) {
	db := testutil.Database(t)
	user := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'quota@example.test','fixture-hash','viewer')", user); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{JWTSecret: "test-only-secret-012345678901234567890123456789", JWTIssuer: "auth", JWTAudience: "helmsman", JWTExpiry: time.Hour}
	store := &Store{DB: db}
	var group sync.WaitGroup
	results := make(chan error, 24)
	for range 24 {
		group.Add(1)
		go func() {
			defer group.Done()
			_, _, err := store.Start(context.Background(), cfg, user, "quota@example.test", "viewer", 1, "")
			results <- err
		}()
	}
	group.Wait()
	close(results)
	success, limited := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrQuota) {
			limited++
		} else {
			t.Fatal(err)
		}
	}
	if success != 20 || limited != 4 {
		t.Fatal("quota race", success, limited)
	}
	if _, err := db.Exec("UPDATE users SET session_version=session_version+1 WHERE id=$1", user); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Start(context.Background(), cfg, user, "quota@example.test", "viewer", 1, ""); !errors.Is(err, ErrInactive) {
		t.Fatal("stale version signed in", err)
	}
	if _, _, err := store.Start(context.Background(), cfg, user, "quota@example.test", "viewer", 2, ""); err != nil {
		t.Fatal("stale sessions consumed quota", err)
	}
}
