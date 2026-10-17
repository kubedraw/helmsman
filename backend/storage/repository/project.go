package repository

import (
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
	Delete(string, string) error
}
type AccessRepository interface {
	UpdateAs(*Project, string) error
	DeleteAs(string, string) error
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
	now := time.Now().UTC()
	var topology any
	if len(p.Topology) > 0 {
		topology = p.Topology
	}
	err := r.db.QueryRow("INSERT INTO projects(id,name,description,user_id,topology,status,created_at,updated_at,team_id) SELECT $1,$2,$3,$4,$5,$6,$7,$7,$8 WHERE ($8::uuid IS NULL AND EXISTS(SELECT 1 FROM users WHERE id=$4 AND role IN ('editor','admin'))) OR EXISTS(SELECT 1 FROM team_members WHERE team_id=$8 AND user_id=$4 AND role IN ('owner','admin','editor')) RETURNING created_at,updated_at,revision", p.ID, p.Name, p.Description, p.UserID, topology, p.Status, now, p.TeamID).Scan(&p.CreatedAt, &p.UpdatedAt, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	p.AccessRole = "owner"
	if p.TeamID != nil {
		err = r.db.QueryRow("SELECT role FROM team_members WHERE team_id=$1 AND user_id=$2", p.TeamID, p.UserID).Scan(&p.AccessRole)
	}
	return err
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
	var topology any
	if len(p.Topology) > 0 {
		topology = p.Topology
	}
	err := r.db.QueryRow("UPDATE projects p SET name=$3,description=$4,topology=$5,status=$6,updated_at=now() WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" AND p.revision=$7 RETURNING revision,updated_at", p.ID, actor, p.Name, p.Description, topology, p.Status, p.Revision).Scan(&p.Revision, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	return err
}
func (r *projectRepository) Delete(id, user string) error { return r.DeleteAs(id, user) }
func (r *projectRepository) DeleteAs(id, actor string) error {
	result, err := r.db.Exec("DELETE FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.project_id=p.id AND j.status IN ('queued','running'))", id, actor)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrConflict
	}
	return err
}
