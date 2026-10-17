package jobs

import (
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/lib/pq"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func testStore(t *testing.T) (*Store, string, string) {
	t.Helper()
	dsn := os.Getenv("HELMSMAN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("HELMSMAN_TEST_DATABASE_URL is required for PostgreSQL integration")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_jobs_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = root.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = root.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE"); _ = root.Close() })
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(12)
	t.Cleanup(func() { _ = db.Close() })
	if err = migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	owner, project := uuid.NewString(), uuid.NewString()
	if _, err = db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'owner@example.test','hash','editor')", owner); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO projects(id,name,user_id,topology) VALUES($1,'project',$2,$3)", project, owner, "{\"nodes\":[],\"edges\":[]}"); err != nil {
		t.Fatal(err)
	}
	return &Store{DB: db}, owner, project
}
func TestSnapshotAccessRevisionAndHistory(t *testing.T) {
	s, user, p := testStore(t)
	ctx := context.Background()
	if _, err := s.Create(ctx, uuid.NewString(), p, 1, "simulation", 60); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	j, err := s.Create(ctx, user, p, 1, "simulation", 60)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, j.ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, user, p, 1, "simulation", 60); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate active job", err)
	}
	if _, err = s.DB.Exec("UPDATE projects SET topology=$2 WHERE id=$1", p, "{\"nodes\":[{\"id\":\"new\"}],\"edges\":[]}"); err != nil {
		t.Fatal(err)
	}
	captured, err := s.Get(ctx, j.ID, user)
	if err != nil || strings.Contains(string(captured.Topology), "new") {
		t.Fatal("snapshot changed", err)
	}
	if _, err = s.Cancel(ctx, j.ID, user); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, user, p, 1, "simulation", 60); !errors.Is(err, ErrConflict) {
		t.Fatal("stale graph", err)
	}
	if _, err = s.DB.Exec("DELETE FROM projects WHERE id=$1", p); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, j.ID, user); err != nil {
		t.Fatal("history lost", err)
	}
}
func TestConcurrentClaimCancelFenceAndEventReplay(t *testing.T) {
	s, user, p := testStore(t)
	ctx := context.Background()
	j, err := s.Create(ctx, user, p, 1, "simulation", 60)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	claimed := make(chan *Claimed, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, e := s.Claim(ctx, "simulation")
			if e != nil {
				t.Error(e)
			}
			if c != nil {
				claimed <- c
			}
		}()
	}
	wg.Wait()
	close(claimed)
	var c *Claimed
	count := 0
	for v := range claimed {
		c = v
		count++
	}
	if count != 1 {
		t.Fatalf("claimed %d times", count)
	}
	if err = s.Emit(ctx, c, "step", "verified", "one", "verified"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(ctx, j.ID, user); err != nil {
		t.Fatal(err)
	}
	if err = s.Finish(ctx, c, "succeeded", "plan_verified", ""); err != nil {
		t.Fatal(err)
	}
	end, err := s.Get(ctx, j.ID, user)
	if err != nil || end.Status != "cancelled" || end.ResultCode != "cancelled" {
		t.Fatal(end, err)
	}
	if err = s.Emit(ctx, c, "step", "late", "one", "succeeded"); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("late event accepted", err)
	}
	all, err := s.Events(ctx, j.ID, user, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range all {
		if e.Sequence != int64(i+1) {
			t.Fatal("sequence gap", all)
		}
	}
	replay, err := s.Events(ctx, j.ID, user, 2)
	if err != nil || len(replay) != len(all)-2 {
		t.Fatal("bad replay", err)
	}
}
func TestLeaseLossIsInterruptedNeverRequeued(t *testing.T) {
	s, user, p := testStore(t)
	ctx := context.Background()
	j, err := s.Create(ctx, user, p, 1, "execution", 60)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(ctx, "planning")
	if err != nil || c == nil {
		t.Fatal("planning claim failed", err)
	}
	if _, err = s.DB.Exec("UPDATE jobs SET lease_until=now()-interval '1 second' WHERE id=$1", j.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Finish(ctx, c, "succeeded", "installed", ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("expired runner accepted", err)
	}
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	end, err := s.Get(ctx, j.ID, user)
	if err != nil || end.Status != "interrupted" {
		t.Fatal(end, err)
	}
	next, err := s.Claim(ctx, "planning")
	if err != nil || next != nil {
		t.Fatal("execution retried", err)
	}
}
func TestWorkerCancellationAndDeadline(t *testing.T) {
	for _, mode := range []string{"cancel", "timeout", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			s, user, p := testStore(t)
			ctx := context.Background()
			j, err := s.Create(ctx, user, p, 1, "simulation", 10)
			if err != nil {
				t.Fatal(err)
			}
			c, err := s.Claim(ctx, "simulation")
			if err != nil {
				t.Fatal(err)
			}
			parent, stop := context.WithCancel(ctx)
			defer stop()
			if mode == "timeout" {
				c.Timeout = 25 * time.Millisecond
			}
			if mode == "shutdown" {
				stop()
			}
			if mode == "cancel" {
				if _, err = s.Cancel(ctx, j.ID, user); err != nil {
					t.Fatal(err)
				}
			}
			s.runClaim(parent, c, func(ctx context.Context, _ *Claimed, _ func(string, string, string, string) error) (string, error) {
				<-ctx.Done()
				return "cancelled", ctx.Err()
			})
			end, err := s.Get(ctx, j.ID, user)
			if err != nil {
				t.Fatal(err)
			}
			want := "cancelled"
			if mode == "timeout" {
				want = "failed"
			}
			if mode == "shutdown" {
				want = "interrupted"
			}
			if end.Status != want {
				t.Fatal(end.Status, want)
			}
		})
	}
}

func TestMetadataEditRequiresFreshJobRevision(t *testing.T) {
	s, user, project := testStore(t)
	if _, err := s.DB.Exec("UPDATE projects SET description='Changed by another editor' WHERE id=$1", project); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.Create(ctx, user, project, 1, "simulation", 60); !errors.Is(err, ErrConflict) {
		t.Fatal("stale metadata revision captured", err)
	}
	job, err := s.Create(ctx, user, project, 2, "simulation", 60)
	if err != nil || job.GraphRevision != 2 {
		t.Fatal("fresh snapshot failed", err)
	}
	if _, err := s.DB.Exec("UPDATE projects SET name='Later' WHERE id=$1", project); err != nil {
		t.Fatal(err)
	}
	captured, err := s.Get(ctx, job.ID, user)
	if err != nil || captured.GraphRevision != 2 || string(captured.Topology) != string(job.Topology) {
		t.Fatal("job snapshot changed", err)
	}
}
