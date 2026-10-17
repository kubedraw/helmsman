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
	"github.com/kubedraw/helmsman/backend/shared/permissions"
)

type Result struct {
	Analysis api.AnalyzeResponse  `json:"analysis"`
	Bundle   api.GenerateResponse `json:"bundle"`
}

func (s *Store) SaveResult(ctx context.Context, c *Claimed, result Result) error {
	var total int
	for _, a := range result.Bundle.Artifacts {
		total += len(a.Content)
		if total > 32<<20 {
			return errors.New("artifact quota exceeded")
		}
		if fmt.Sprintf("%x", sha256.Sum256([]byte(a.Content))) != a.Sha256 {
			return errors.New("artifact checksum mismatch")
		}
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
	analysis, err := json.Marshal(result.Analysis)
	if err != nil {
		return err
	}
	bundle, err := json.Marshal(result.Bundle)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO job_results(job_id,analysis,bundle) VALUES($1,$2,$3)", id, analysis, bundle); err != nil {
		return err
	}
	for _, a := range result.Bundle.Artifacts {
		if _, err = tx.ExecContext(ctx, "INSERT INTO job_artifacts(id,job_id,path,kind,mode,node_id,sha256,content) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", uuid.NewString(), id, a.Path, a.Kind, a.Mode, a.NodeID, a.Sha256, []byte(a.Content)); err != nil {
			return err
		}
	}
	if err = event(ctx, tx, id, "artifacts", "Generated artifacts saved", "", ""); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Result(ctx context.Context, id, user string) (Result, error) {
	if _, err := s.Get(ctx, id, user); err != nil {
		return Result{}, err
	}
	var a, b []byte
	var result Result
	err := s.DB.QueryRowContext(ctx, "SELECT r.analysis,r.bundle FROM job_results r JOIN jobs j ON j.id=r.job_id WHERE r.job_id=$1 AND "+permissions.Predicate("j", "$2", false), id, user).Scan(&a, &b)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(a, &result.Analysis); err != nil {
		return result, err
	}
	err = json.Unmarshal(b, &result.Bundle)
	return result, err
}
func (s *Store) Artifacts(ctx context.Context, id, user string) ([]api.RunArtifact, error) {
	if _, err := s.Get(ctx, id, user); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT a.id,a.job_id,a.path,a.kind,a.mode,a.node_id,a.sha256,octet_length(a.content) FROM job_artifacts a JOIN jobs j ON j.id=a.job_id WHERE a.job_id=$1 AND "+permissions.Predicate("j", "$2", false)+" ORDER BY a.path", id, user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	items := []api.RunArtifact{}
	for rows.Next() {
		var a api.RunArtifact
		if err = rows.Scan(&a.ID, &a.JobID, &a.Path, &a.Kind, &a.Mode, &a.NodeID, &a.Sha256, &a.Size); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}
func (s *Store) Artifact(ctx context.Context, id, user string) (string, []byte, error) {
	if err := s.CheckCredential(ctx); err != nil {
		return "", nil, err
	}
	var path string
	var data []byte
	err := s.DB.QueryRowContext(ctx, "SELECT a.path,a.content FROM job_artifacts a JOIN jobs j ON j.id=a.job_id WHERE a.id=$1 AND "+permissions.Predicate("j", "$2", false), id, user).Scan(&path, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return path, data, err
}
