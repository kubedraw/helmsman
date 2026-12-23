package runner

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/testutil"
	"strings"
	"testing"
)

func TestPostgresWorkerPersistsActualTasksAndUnknownTermination(t *testing.T) {
	for _, name := range []string{"success", "unknown", "preflight"} {
		t.Run(name, func(t *testing.T) {
			unknown := name == "unknown"
			preflight := name == "preflight"
			r, m, c, clients := fixture(t)
			db := testutil.Database(t)
			ctx := context.Background()
			user := c.Job.UserID
			project := uuid.NewString()
			if _, e := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'runner@example.test','hash','editor')", user); e != nil {
				t.Fatal(e)
			}
			if _, e := db.Exec("INSERT INTO projects(id,name,user_id,topology) VALUES($1,'runner',$2,$3)", project, user, string(c.Job.Topology)); e != nil {
				t.Fatal(e)
			}
			store := &jobs.Store{DB: db}
			created, e := store.Create(ctx, user, project, 1, "execution", 60)
			if e != nil {
				t.Fatal(e)
			}
			planning, e := store.Claim(ctx, "planning")
			if e != nil || planning == nil {
				t.Fatal(e)
			}
			if e = store.SaveResult(ctx, planning, m.result); e != nil {
				t.Fatal(e)
			}
			if e = store.SaveTasks(ctx, planning, m.result.Bundle.Steps); e != nil {
				t.Fatal(e)
			}
			if e = store.Handoff(ctx, planning); e != nil {
				t.Fatal(e)
			}
			c, e = store.Claim(ctx, "execution")
			if e != nil || c == nil {
				t.Fatal(e)
			}
			r.Store = store
			if unknown {
				clients["10.0.0.10"].failure = "lost"
			}
			if preflight {
				clients["10.0.0.21"].failure = "preflight"
			}
			code, e := r.Process(ctx, c, func(kind, message, step, status string) error { return store.Emit(ctx, c, kind, message, step, status) })
			status := "succeeded"
			if unknown {
				status = "interrupted"
				if !errors.Is(e, jobs.ErrInterrupted) {
					t.Fatal(e)
				}
			} else if preflight {
				status = "failed"
				if e == nil || code != "host_preflight_failed" {
					t.Fatal(code, e)
				}
			} else if e != nil {
				t.Fatal(e)
			}
			if e = store.Finish(ctx, c, status, code, ""); e != nil {
				t.Fatal(e)
			}
			actual, e := store.Get(ctx, created.ID, user)
			if e != nil || actual.Status != status || actual.GraphRevision != 1 {
				t.Fatal(actual, e)
			}
			tasks, e := store.Tasks(ctx, created.ID, user)
			if e != nil || len(tasks) != len(m.result.Bundle.Steps) {
				t.Fatal(tasks, e)
			}
			if preflight {
				for _, task := range tasks {
					if task.Status != "skipped" || task.StartedAt != nil || task.ExitCode != nil {
						t.Fatal("preflight must not start tasks", task)
					}
				}
				events, err := store.Events(ctx, created.ID, user, 0)
				if err != nil {
					t.Fatal(err)
				}
				failedEvents := 0
				for _, event := range events {
					if strings.Contains(event.Message, "private-fixture") {
						t.Fatal("untrusted preflight output persisted")
					}
					if event.Kind == "host" && event.Status == "failed" {
						failedEvents++
						if !strings.Contains(event.Message, "worker-02") || !strings.Contains(event.Message, "SSH or preflight command failed") {
							t.Fatal(event)
						}
					}
				}
				if failedEvents != 1 {
					t.Fatal("expected one failed host event", failedEvents)
				}
			} else if !unknown {
				for _, task := range tasks {
					if task.Status != "succeeded" || task.ExitCode == nil || *task.ExitCode != 0 {
						t.Fatal(task)
					}
				}
			}
			var locks int
			if e = db.QueryRow("SELECT count(*) FROM execution_host_locks WHERE job_id=$1", created.ID).Scan(&locks); e != nil {
				t.Fatal(e)
			}
			if unknown && locks != len(r.Inventory.Hosts) || !unknown && locks != 0 {
				t.Fatal("incorrect reservation state", locks)
			}
			result, e := store.Result(ctx, created.ID, user)
			if e != nil {
				t.Fatal(e)
			}
			for _, a := range result.Bundle.Artifacts {
				if strings.Contains(a.Content, "abcdef.0123456789abcdef") || strings.Contains(a.Content, "BEGIN RSA PRIVATE KEY") {
					t.Fatal("runtime secret stored as artifact")
				}
			}
		})
	}
}
