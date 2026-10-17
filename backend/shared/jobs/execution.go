package jobs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/permissions"
	"sort"
	"time"
)

var ErrHandedOff = errors.New("job handed off to executor")
var ErrCancelled = errors.New("remote cancellation confirmed")
var ErrInterrupted = errors.New("remote outcome unknown")
var ErrHostBusy = errors.New("host reserved by another run; verify its outcome before releasing the reservation")
var ErrLogLimit = errors.New("job log quota exceeded")

const credentialAlive = "(api_token_id IS NULL OR EXISTS(SELECT 1 FROM api_tokens t WHERE t.id=jobs.api_token_id AND t.revoked_at IS NULL AND t.expires_at>now()))"

func (s *Store) fence(ctx context.Context, tx *sql.Tx, c *Claimed, allowCancel bool) error {
	var cancelled, allowed bool
	e := tx.QueryRowContext(ctx, "SELECT cancel_requested,("+permissions.Predicate("jobs", "jobs.user_id", true)+" AND "+credentialAlive+") FROM jobs WHERE id=$1 AND runner_id=$2 AND status='running' AND lease_until>now() FOR UPDATE", c.Job.ID, c.Runner).Scan(&cancelled, &allowed)
	if errors.Is(e, sql.ErrNoRows) {
		return ErrLeaseLost
	}
	if e != nil {
		return e
	}
	if !allowCancel && (cancelled || !allowed) {
		return context.Canceled
	}
	return nil
}
func (s *Store) SaveTasks(ctx context.Context, c *Claimed, steps []api.GenerationStep) error {
	if len(steps) == 0 || len(steps) > 2000 {
		return errors.New("invalid execution task count")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer cleanup.Rollback(tx)
	if e = s.fence(ctx, tx, c, false); e != nil {
		return e
	}
	if c.Job.Mode != "execution" || c.Job.Phase != "plan" {
		return errors.New("invalid planning phase")
	}
	var rawBundle []byte
	if e = tx.QueryRowContext(ctx, "SELECT bundle FROM job_results WHERE job_id=$1", c.Job.ID).Scan(&rawBundle); e != nil {
		return e
	}
	var bundle api.GenerateResponse
	if e = json.Unmarshal(rawBundle, &bundle); e != nil {
		return e
	}
	expected, _ := json.Marshal(bundle.Steps)
	actual, _ := json.Marshal(steps)
	if !bytes.Equal(expected, actual) {
		return errors.New("tasks differ from the immutable generated plan")
	}
	seen := map[string]bool{}
	for index, step := range steps {
		if step.Id == "" || seen[step.Id] {
			return errors.New("duplicate task")
		}
		for _, dep := range step.DependsOn {
			if !seen[dep] {
				return errors.New("invalid task dependency order")
			}
		}
		seen[step.Id] = true
		dependencies := step.DependsOn
		if dependencies == nil {
			dependencies = []string{}
		}
		encoded, _ := json.Marshal(dependencies)
		_, e = tx.ExecContext(ctx, "INSERT INTO job_tasks(id,job_id,ordinal,step_id,node_id,host,stage,scope,artifact_path,depends_on) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)", uuid.NewString(), c.Job.ID, index, step.Id, step.NodeID, step.Host, step.Stage, step.Scope, step.ArtifactPath, encoded)
		if e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *Store) Handoff(ctx context.Context, c *Claimed) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer cleanup.Rollback(tx)
	if e = s.fence(ctx, tx, c, false); e != nil {
		return e
	}
	if c.Job.Mode != "execution" || c.Job.Phase != "plan" {
		return errors.New("invalid handoff")
	}
	var count int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM job_tasks WHERE job_id=$1", c.Job.ID).Scan(&count); e != nil {
		return e
	}
	if count == 0 {
		return errors.New("execution tasks missing")
	}
	var result bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM job_results WHERE job_id=$1)", c.Job.ID).Scan(&result); e != nil {
		return e
	}
	if !result {
		return errors.New("immutable result missing")
	}
	_, e = tx.ExecContext(ctx, "UPDATE jobs SET phase='execute',status='queued',runner_id=NULL,lease_until=NULL WHERE id=$1", c.Job.ID)
	if e != nil {
		return e
	}
	if e = event(ctx, tx, c.Job.ID, "phase", "Plan persisted; waiting for executor", "", "queued"); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) SavedResult(ctx context.Context, c *Claimed) (Result, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Result{}, e
	}
	defer cleanup.Rollback(tx)
	if e = s.fence(ctx, tx, c, false); e != nil {
		return Result{}, e
	}
	var a, b []byte
	e = tx.QueryRowContext(ctx, "SELECT analysis,bundle FROM job_results WHERE job_id=$1", c.Job.ID).Scan(&a, &b)
	if e != nil {
		return Result{}, e
	}
	var result Result
	if e = json.Unmarshal(a, &result.Analysis); e != nil {
		return Result{}, e
	}
	if e = json.Unmarshal(b, &result.Bundle); e != nil {
		return Result{}, e
	}
	return result, tx.Commit()
}
func (s *Store) Tasks(ctx context.Context, id, user string) ([]api.JobTask, error) {
	if _, e := s.Get(ctx, id, user); e != nil {
		return nil, e
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,step_id,node_id,host,stage,scope,artifact_path,status,started_at,completed_at,exit_code,message FROM job_tasks WHERE job_id=$1 ORDER BY ordinal", id)
	if e != nil {
		return nil, e
	}
	defer cleanup.Close(rows)
	items := []api.JobTask{}
	for rows.Next() {
		var t api.JobTask
		if e = rows.Scan(&t.ID, &t.StepID, &t.NodeID, &t.Host, &t.Stage, &t.Scope, &t.ArtifactPath, &t.Status, &t.StartedAt, &t.CompletedAt, &t.ExitCode, &t.Message); e != nil {
			return nil, e
		}
		items = append(items, t)
	}
	return items, rows.Err()
}
func (s *Store) BeginTask(ctx context.Context, c *Claimed, step string) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer cleanup.Rollback(tx)
	if e = s.fence(ctx, tx, c, false); e != nil {
		return e
	}
	if c.Job.Phase != "execute" {
		return errors.New("invalid execution phase")
	}
	var id string
	e = tx.QueryRowContext(ctx, `UPDATE job_tasks t SET status='running',runner_id=$3,started_at=now(),message='Attempting task'
 WHERE job_id=$1 AND step_id=$2 AND status='pending'
 AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements_text(t.depends_on) d WHERE NOT EXISTS(SELECT 1 FROM job_tasks p WHERE p.job_id=t.job_id AND p.step_id=d.value AND p.status='succeeded')) RETURNING id`, c.Job.ID, step, c.Runner).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return errors.New("task missing, already attempted or prerequisites incomplete")
	}
	if e != nil {
		return e
	}
	if e = event(ctx, tx, c.Job.ID, "task", "Task attempt started", step, "running"); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) FinishTask(ctx context.Context, c *Claimed, step, status string, exit *int, message string) error {
	if status != "succeeded" && status != "failed" && status != "cancelled" && status != "interrupted" {
		return errors.New("invalid task outcome")
	}
	if status == "succeeded" && (exit == nil || *exit != 0) {
		return errors.New("success requires confirmed zero exit")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer cleanup.Rollback(tx)
	if e = s.fence(ctx, tx, c, true); e != nil {
		return e
	}
	var id string
	e = tx.QueryRowContext(ctx, "UPDATE job_tasks SET status=$4,exit_code=$5,message=$6,completed_at=now() WHERE job_id=$1 AND step_id=$2 AND runner_id=$3 AND status='running' RETURNING id", c.Job.ID, step, c.Runner, status, exit, message).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return ErrLeaseLost
	}
	if e != nil {
		return e
	}
	if e = event(ctx, tx, c.Job.ID, "task", message, step, status); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) ReserveHosts(ctx context.Context, c *Claimed, hosts []string) error {
	if c.Job.Phase != "execute" {
		return errors.New("invalid execution phase")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer cleanup.Rollback(tx)
	if e = s.fence(ctx, tx, c, false); e != nil {
		return e
	}
	sort.Strings(hosts)
	for i, host := range hosts {
		if host == "" || (i > 0 && hosts[i-1] == host) {
			continue
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO execution_host_locks(host,job_id,runner_id,lease_until) VALUES($1,$2,$3,now()+interval '30 seconds') ON CONFLICT DO NOTHING", host, c.Job.ID, c.Runner); e != nil {
			return e
		}
		var job, runner string
		if e = tx.QueryRowContext(ctx, "SELECT job_id,runner_id FROM execution_host_locks WHERE host=$1 FOR UPDATE", host).Scan(&job, &runner); e != nil {
			return e
		}
		if job != c.Job.ID || runner != c.Runner {
			return ErrHostBusy
		}
	}
	return tx.Commit()
}

// Only a worker that has confirmed all of its remote processes stopped may release reservations.
// Expired reservations deliberately block other jobs; lease expiry does not prove a process stopped.
func (s *Store) ReleaseHosts(ctx context.Context, c *Claimed) error {
	_, e := s.DB.ExecContext(ctx, "DELETE FROM execution_host_locks WHERE job_id=$1 AND runner_id=$2", c.Job.ID, c.Runner)
	return e
}
func (s *Store) refreshHosts(ctx context.Context, c *Claimed) error {
	_, e := s.DB.ExecContext(ctx, "UPDATE execution_host_locks SET lease_until=now()+interval '30 seconds' WHERE job_id=$1 AND runner_id=$2", c.Job.ID, c.Runner)
	return e
}
func (s *Store) Remaining(ctx context.Context, id string) (time.Duration, error) {
	var seconds float64
	e := s.DB.QueryRowContext(ctx, "SELECT GREATEST(EXTRACT(EPOCH FROM deadline_at-now()),0) FROM jobs WHERE id=$1", id).Scan(&seconds)
	return time.Duration(seconds * float64(time.Second)), e
}
