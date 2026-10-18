package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/permissions"
	"time"
)

type Project = api.Project

var ErrForbidden = errors.New("insufficient project permissions")
var ErrConflict = errors.New("project changed or has an active job")

type ProjectRepository interface {
	Create(*Project) error
	GetByID(string, string) (*Project, error)
	List(string) ([]Project, error)
	Update(*Project) error
	Delete(string, string, int64) error
}
type AccessRepository interface {
	UpdateAs(*Project, string) error
	DeleteAs(string, string, int64) error
}
type projectRepository struct{ db *sql.DB }

func NewProjectRepository(db *sql.DB) ProjectRepository { return &projectRepository{db: db} }

const fields = "p.id,p.name,p.description,p.user_id,p.topology,p.status,p.created_at,p.updated_at,p.revision,p.team_id,COALESCE((SELECT role FROM team_members m WHERE m.team_id=p.team_id AND m.user_id=$2),'owner')"

type scanner interface{ Scan(...any) error }

func scan(row scanner) (*Project, error) {
	var p Project
	var topology sql.NullString
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.UserID, &topology, &p.Status, &p.CreatedAt, &p.UpdatedAt, &p.Revision, &p.TeamID, &p.AccessRole)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if topology.Valid {
		p.Topology = json.RawMessage(topology.String)
	}
	return &p, nil
}
func (r *projectRepository) Create(p *Project) error {
	tx, err := actorTransaction(context.Background(), r.db, p.UserID)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	now := time.Now().UTC()
	var topology any
	if len(p.Topology) > 0 {
		topology = p.Topology
	}
	err = tx.QueryRow("INSERT INTO projects(id,name,description,user_id,topology,status,created_at,updated_at,team_id) SELECT $1,$2,$3,$4,$5,$6,$7,$7,$8 WHERE ($8::uuid IS NULL AND EXISTS(SELECT 1 FROM users WHERE id=$4 AND role IN ('editor','admin'))) OR EXISTS(SELECT 1 FROM team_members WHERE team_id=$8 AND user_id=$4 AND role IN ('owner','admin','editor')) RETURNING created_at,updated_at,revision", p.ID, p.Name, p.Description, p.UserID, topology, p.Status, now, p.TeamID).Scan(&p.CreatedAt, &p.UpdatedAt, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	p.AccessRole = "owner"
	if p.TeamID != nil {
		err = tx.QueryRow("SELECT role FROM team_members WHERE team_id=$1 AND user_id=$2", p.TeamID, p.UserID).Scan(&p.AccessRole)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (r *projectRepository) GetByID(id, user string) (*Project, error) {
	return scan(r.db.QueryRow("SELECT "+fields+" FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", false), id, user))
}
func (r *projectRepository) List(user string) ([]Project, error) {
	rows, err := r.db.Query("SELECT "+fields+" FROM projects p WHERE $1::text='' AND "+permissions.Predicate("p", "$2", false)+" ORDER BY p.updated_at DESC,p.id LIMIT 100", "", user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	items := []Project{}
	for rows.Next() {
		p, e := scan(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, *p)
	}
	return items, rows.Err()
}
func (r *projectRepository) Update(p *Project) error { return r.UpdateAs(p, p.UserID) }
func (r *projectRepository) UpdateAs(p *Project, actor string) error {
	ctx := context.Background()
	tx, err := actorTransaction(ctx, r.db, actor)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	if err = updateProjectTx(ctx, tx, p, actor); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *projectRepository) Delete(id, user string, revision int64) error {
	return r.DeleteAs(id, user, revision)
}
func (r *projectRepository) DeleteAs(id, actor string, revision int64) error {
	if revision < 1 {
		return ErrConflict
	}
	tx, err := r.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	// Serialize with saves and job creation. The following DELETE gets a fresh
	// statement snapshot after a job creator releases the project row lock.
	var current int64
	err = tx.QueryRow("SELECT p.revision FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" FOR UPDATE", id, actor).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if current != revision {
		return ErrConflict
	}
	result, err := tx.Exec("DELETE FROM projects p WHERE p.id=$1 AND p.revision=$3 AND "+permissions.Predicate("p", "$2", true)+" AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.project_id=p.id AND j.status IN ('queued','running'))", id, actor, revision)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}
