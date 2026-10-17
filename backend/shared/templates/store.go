package templates

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/lib/pq"
)

var ErrNotFound = errors.New("template not found")
var ErrConflict = errors.New("template revision changed or name already exists")
var ErrQuota = errors.New("template quota exceeded")

type Store struct{ DB *sql.DB }

const columns = "id,user_id,name,description,revision,created_at,updated_at"

type scanner interface{ Scan(...any) error }

func scan(row scanner, graph bool) (api.SavedTemplate, error) {
	var t api.SavedTemplate
	v := []any{&t.ID, &t.UserID, &t.Name, &t.Description, &t.Revision, &t.CreatedAt, &t.UpdatedAt}
	var raw []byte
	if graph {
		v = append(v, &raw)
	}
	err := row.Scan(v...)
	if graph {
		t.Topology = json.RawMessage(raw)
	}
	return t, err
}
func (s *Store) List(ctx context.Context, user string) ([]api.SavedTemplate, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+columns+" FROM templates WHERE user_id=$1 ORDER BY updated_at DESC,id LIMIT 100", user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	result := []api.SavedTemplate{}
	for rows.Next() {
		t, e := scan(rows, false)
		if e != nil {
			return nil, e
		}
		result = append(result, t)
	}
	return result, rows.Err()
}
func (s *Store) Get(ctx context.Context, id, user string) (api.SavedTemplate, error) {
	t, err := scan(s.DB.QueryRowContext(ctx, "SELECT "+columns+",topology FROM templates WHERE id=$1 AND user_id=$2", id, user), true)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return t, err
}
func conflict(err error) error {
	var p *pq.Error
	if errors.As(err, &p) && p.Code == "23505" {
		return ErrConflict
	}
	return err
}
func (s *Store) Save(ctx context.Context, id, user string, req api.SaveTemplateRequest) (api.SavedTemplate, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return api.SavedTemplate{}, err
	}
	defer cleanup.Rollback(tx)
	var t api.SavedTemplate
	if id == "" {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1))", user); err != nil {
			return t, err
		}
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM templates WHERE user_id=$1", user).Scan(&count); err != nil {
			return t, err
		}
		if count >= 100 {
			return t, ErrQuota
		}
		id = uuid.NewString()
		t, err = scan(tx.QueryRowContext(ctx, "INSERT INTO templates(id,user_id,name,description,topology) VALUES($1,$2,$3,$4,$5) RETURNING "+columns+",topology", id, user, req.Name, req.Description, req.Topology), true)
	} else {
		if req.ExpectedRevision == nil {
			return t, ErrConflict
		}
		var old int64
		err = tx.QueryRowContext(ctx, "SELECT revision FROM templates WHERE id=$1 AND user_id=$2 FOR UPDATE", id, user).Scan(&old)
		if errors.Is(err, sql.ErrNoRows) {
			return t, ErrNotFound
		}
		if err != nil {
			return t, err
		}
		if old != *req.ExpectedRevision {
			return t, ErrConflict
		}
		t, err = scan(tx.QueryRowContext(ctx, "UPDATE templates SET name=$3,description=$4,topology=$5,revision=revision+1,updated_at=now() WHERE id=$1 AND user_id=$2 RETURNING "+columns+",topology", id, user, req.Name, req.Description, req.Topology), true)
	}
	if err != nil {
		return t, conflict(err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO template_versions(template_id,revision,topology) VALUES($1,$2,$3)", id, t.Revision, t.Topology); err != nil {
		return t, err
	}
	return t, tx.Commit()
}
func (s *Store) Delete(ctx context.Context, id, user string) error {
	result, err := s.DB.ExecContext(ctx, "DELETE FROM templates WHERE id=$1 AND user_id=$2", id, user)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
