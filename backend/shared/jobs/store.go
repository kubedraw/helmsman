// Package jobs stores immutable graph snapshots and a durable, fenced job queue.
package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/permissions"
	"github.com/lib/pq"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrNotFound = errors.New("job or project not found")
var ErrConflict = errors.New("graph revision changed or an active job already exists")
var ErrLeaseLost = errors.New("job lease lost")
var ErrQuota = errors.New("job queue quota exceeded")

type Store struct{ DB *sql.DB }
type Claimed struct {
	Job     api.Job
	Runner  string
	Timeout time.Duration
}

const columns = "id,project_id,user_id,mode,status,graph_revision,topology,topology_hash,created_at,started_at,completed_at,cancel_requested,error,result_code,team_id,phase,deadline_at"

type scanner interface{ Scan(...any) error }

func scan(row scanner) (api.Job, error) {
	var j api.Job
	var graph []byte
	err := row.Scan(&j.ID, &j.ProjectID, &j.UserID, &j.Mode, &j.Status, &j.GraphRevision, &graph, &j.TopologyHash, &j.CreatedAt, &j.StartedAt, &j.CompletedAt, &j.CancelRequested, &j.Error, &j.ResultCode, &j.TeamID, &j.Phase, &j.DeadlineAt)
	j.Topology = json.RawMessage(graph)
	return j, err
}
func (s *Store) Create(ctx context.Context, user, project string, revision int64, mode string, seconds int) (api.Job, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return api.Job{}, err
	}
	defer cleanup.Rollback(tx)
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", user); err != nil {
		return api.Job{}, err
	}
	var graph []byte
	var actual int64
	var team *string
	err = tx.QueryRowContext(ctx, "SELECT p.topology,p.revision,p.team_id FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" FOR UPDATE", project, user).Scan(&graph, &actual, &team)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Job{}, ErrNotFound
	}
	if err != nil {
		return api.Job{}, err
	}
	if actual != revision {
		return api.Job{}, ErrConflict
	}
	if len(graph) == 0 || string(graph) == "null" {
		return api.Job{}, ErrConflict
	}
	var queued int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE user_id=$1 AND status IN ('queued','running')", user).Scan(&queued); err != nil {
		return api.Job{}, err
	}
	if queued >= 8 {
		return api.Job{}, ErrQuota
	}
	id := uuid.NewString()
	hash := fmt.Sprintf("%x", sha256.Sum256(graph))
	j, err := scan(tx.QueryRowContext(ctx, `INSERT INTO jobs(id,project_id,user_id,mode,status,graph_revision,topology,topology_hash,timeout_seconds,team_id,api_token_id)
 VALUES($1,$2,$3,$4,'queued',$5,$6,$7,$8,$9,NULLIF($10,'')::uuid) RETURNING `+columns, id, project, user, mode, revision, graph, hash, seconds, team, middleware.APITokenID(ctx)))
	if err != nil {
		var p *pq.Error
		if errors.As(err, &p) && p.Code == "23505" {
			return api.Job{}, ErrConflict
		}
		return api.Job{}, err
	}
	if err = event(ctx, tx, id, "status", "Job queued", "", "queued"); err != nil {
		return api.Job{}, err
	}
	return j, tx.Commit()
}
func (s *Store) Get(ctx context.Context, id, user string) (api.Job, error) {
	if err := s.CheckCredential(ctx); err != nil {
		return api.Job{}, err
	}
	j, err := scan(s.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM jobs WHERE id=$1 AND "+permissions.Predicate("jobs", "$2", false), id, user))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return j, err
}
func (s *Store) List(ctx context.Context, user, project string) ([]api.Job, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+columns+" FROM jobs WHERE "+permissions.Predicate("jobs", "$1", false)+" AND ($2='' OR project_id::text=$2) ORDER BY created_at DESC,id DESC LIMIT 100", user, project)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	result := []api.Job{}
	for rows.Next() {
		j, e := scan(rows)
		if e != nil {
			return nil, e
		}
		result = append(result, j)
	}
	return result, rows.Err()
}
func (s *Store) Cancel(ctx context.Context, id, user string) (api.Job, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return api.Job{}, err
	}
	defer cleanup.Rollback(tx)
	j, err := scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM jobs WHERE id=$1 AND "+permissions.Predicate("jobs", "$2", true)+" FOR UPDATE", id, user))
	if errors.Is(err, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	if err != nil {
		return j, err
	}
	if !Terminal(j.Status) && !j.CancelRequested {
		status := j.Status
		if status == "queued" {
			status = "cancelled"
		}
		_, err = tx.ExecContext(ctx, "UPDATE jobs SET cancel_requested=true,status=$2,result_code=CASE WHEN $2='cancelled' THEN 'cancelled' ELSE result_code END,completed_at=CASE WHEN $2='cancelled' THEN now() ELSE completed_at END WHERE id=$1", id, status)
		if err != nil {
			return j, err
		}
		if err = event(ctx, tx, id, "status", "Cancellation requested", "", status); err != nil {
			return j, err
		}
	}
	if err = tx.Commit(); err != nil {
		return j, err
	}
	return s.Get(ctx, id, user)
}
func Terminal(status string) bool {
	return status == "succeeded" || status == "failed" || status == "cancelled" || status == "interrupted"
}
func event(ctx context.Context, tx *sql.Tx, id, kind, message, step, status string) error {
	_, err := tx.ExecContext(ctx, "WITH seq AS (UPDATE jobs SET next_sequence=next_sequence+1 WHERE id=$1 RETURNING next_sequence) INSERT INTO job_events(job_id,sequence,kind,message,step_id,status) SELECT $1,next_sequence,$2,$3,$4,$5 FROM seq", id, kind, message, step, status)
	return err
}
func (s *Store) Claim(ctx context.Context, mode string) (*Claimed, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer cleanup.Rollback(tx)
	runner := uuid.NewString()
	var id string
	var seconds int
	err = tx.QueryRowContext(ctx, "SELECT id,timeout_seconds FROM jobs WHERE status='queued' AND ((mode=$1 AND ($1<>'execution' OR phase='execute')) OR ($1='planning' AND phase='plan')) AND (api_token_id IS NULL OR EXISTS(SELECT 1 FROM api_tokens t WHERE t.id=jobs.api_token_id AND t.revoked_at IS NULL AND t.expires_at>now())) AND "+permissions.Predicate("jobs", "jobs.user_id", true)+" ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1", mode).Scan(&id, &seconds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE jobs SET status='running',started_at=COALESCE(started_at,now()),deadline_at=COALESCE(deadline_at,now()+make_interval(secs=>timeout_seconds)),runner_id=$2,lease_until=now()+interval '30 seconds' WHERE id=$1", id, runner)
	if err != nil {
		return nil, err
	}
	if err = event(ctx, tx, id, "status", "Job started", "", "running"); err != nil {
		return nil, err
	}
	j, err := scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM jobs WHERE id=$1", id))
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	remaining, err := s.Remaining(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Claimed{Job: j, Runner: runner, Timeout: remaining}, nil
}
func (s *Store) Heartbeat(ctx context.Context, c *Claimed) (bool, error) {
	var cancel bool
	err := s.DB.QueryRowContext(ctx, "UPDATE jobs SET lease_until=now()+interval '30 seconds',cancel_requested=cancel_requested OR NOT("+permissions.Predicate("jobs", "$3", true)+") OR (api_token_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM api_tokens t WHERE t.id=jobs.api_token_id AND t.revoked_at IS NULL AND t.expires_at>now())) WHERE id=$1 AND runner_id=$2 AND status='running' AND lease_until>now() RETURNING cancel_requested", c.Job.ID, c.Runner, c.Job.UserID).Scan(&cancel)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrLeaseLost
	}
	if err == nil {
		err = s.refreshHosts(ctx, c)
	}
	return cancel, err
}
func (s *Store) Emit(ctx context.Context, c *Claimed, kind, message, step, status string) error {
	message = strings.ToValidUTF8(message, "�")
	if len(message) > 16<<10 {
		n := 16 << 10
		for n > 0 && !utf8.RuneStart(message[n]) {
			n--
		}
		message = message[:n]
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	var id string
	err = tx.QueryRowContext(ctx, "SELECT id FROM jobs WHERE id=$1 AND runner_id=$2 AND status='running' AND lease_until>now() FOR UPDATE", c.Job.ID, c.Runner).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLeaseLost
	}
	if err != nil {
		return err
	}
	if kind == "log" {
		result, e := tx.ExecContext(ctx, "UPDATE jobs SET log_bytes=log_bytes+$2 WHERE id=$1 AND log_bytes+$2<=8388608", id, len(message))
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if n == 0 {
			return ErrLogLimit
		}
	}
	if err = event(ctx, tx, id, kind, message, step, status); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Finish(ctx context.Context, c *Claimed, status, code, message string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	var actual string
	err = tx.QueryRowContext(ctx, "UPDATE jobs SET status=CASE WHEN cancel_requested AND NOT(mode='execution' AND phase='execute' AND $3='interrupted') THEN 'cancelled' ELSE $3 END,result_code=CASE WHEN cancel_requested AND NOT(mode='execution' AND phase='execute' AND $3='interrupted') THEN 'cancelled' ELSE $4 END,error=$5,completed_at=now(),lease_until=NULL WHERE id=$1 AND runner_id=$2 AND status='running' AND lease_until>now() RETURNING status", c.Job.ID, c.Runner, status, code, message).Scan(&actual)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLeaseLost
	}
	if err != nil {
		return err
	}
	if err = event(ctx, tx, c.Job.ID, "status", "Job finished", "", actual); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Recover(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	rows, err := tx.QueryContext(ctx, "UPDATE jobs SET status=CASE WHEN cancel_requested AND NOT(mode='execution' AND phase='execute') THEN 'cancelled' ELSE 'interrupted' END,result_code='runner_lost',error='Worker lease expired; no commands were automatically retried',completed_at=now(),lease_until=NULL WHERE status='running' AND lease_until<now() RETURNING id,status")
	if err != nil {
		return err
	}
	type item struct{ id, status string }
	items := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.id, &v.status); err != nil {
			cleanup.Close(rows)
			return err
		}
		items = append(items, v)
	}
	err = rows.Err()
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	for _, v := range items {
		if err = event(ctx, tx, v.id, "status", "Worker lost", "", v.status); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "WITH affected AS (UPDATE jobs SET status='cancelled',cancel_requested=true,result_code='authorization_revoked',completed_at=now(),next_sequence=next_sequence+1 WHERE status='queued' AND (NOT "+permissions.Predicate("jobs", "jobs.user_id", true)+" OR (api_token_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM api_tokens t WHERE t.id=jobs.api_token_id AND t.revoked_at IS NULL AND t.expires_at>now()))) RETURNING id,next_sequence) INSERT INTO job_events(job_id,sequence,kind,message,status) SELECT id,next_sequence,'status','Run permission revoked','cancelled' FROM affected"); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Events(ctx context.Context, id, user string, after int64) ([]api.JobEvent, error) {
	if _, err := s.Get(ctx, id, user); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT e.sequence,e.kind,e.message,e.step_id,e.status,e.created_at FROM job_events e JOIN jobs j ON j.id=e.job_id WHERE e.job_id=$1 AND e.sequence>$2 AND "+permissions.Predicate("j", "$3", false)+" ORDER BY e.sequence LIMIT 200", id, after, user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	items := []api.JobEvent{}
	for rows.Next() {
		var v api.JobEvent
		if err = rows.Scan(&v.Sequence, &v.Kind, &v.Message, &v.StepID, &v.Status, &v.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

func (s *Store) CheckCredential(ctx context.Context) error {
	id := middleware.APITokenID(ctx)
	if id == "" {
		return nil
	}
	var active bool
	e := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM api_tokens WHERE id=$1 AND revoked_at IS NULL AND expires_at>now())", id).Scan(&active)
	if e != nil {
		return e
	}
	if !active {
		return ErrNotFound
	}
	return nil
}
