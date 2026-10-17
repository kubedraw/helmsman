package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/permissions"
)

var ErrRevisionNotFound = errors.New("project revision not found")
var ErrInvalidRevision = errors.New("saved project graph is incompatible with the current API")

type ProjectHistoryRepository interface {
	ListRevisions(context.Context, string, string, int64, int) (api.ProjectRevisionPage, error)
	GetRevision(context.Context, string, string, int64) (*api.ProjectRevision, error)
	RestoreRevision(context.Context, string, string, int64, int64) (*Project, error)
}

func actorTransaction(ctx context.Context, db *sql.DB, actor string) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "SELECT set_config('helmsman.actor_id',$1,true)", actor); err != nil {
		cleanup.Rollback(tx)
		return nil, err
	}
	return tx, nil
}

func scanRevision(row scanner) (*api.ProjectRevision, error) {
	var value api.ProjectRevision
	var graph sql.NullString
	err := row.Scan(&value.ProjectID, &value.Revision, &value.Name, &value.Description, &value.Status, &value.CreatedAt, &value.ActorID, &graph)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if graph.Valid {
		value.Topology = []byte(graph.String)
	}
	return &value, nil
}

const historyFields = "h.project_id,h.revision,h.name,h.description,h.status,h.created_at,h.actor_id,h.topology"

func (r *projectRepository) ListRevisions(ctx context.Context, id, user string, before int64, limit int) (api.ProjectRevisionPage, error) {
	page := api.ProjectRevisionPage{Items: []api.ProjectRevisionSummary{}}
	if before < 0 || limit < 1 || limit > 100 {
		return page, errors.New("invalid history page")
	}
	// Fetch only summary columns, never graph/description bodies.
	rows, err := r.db.QueryContext(ctx, "SELECT h.project_id,h.revision,h.name,h.status,h.created_at,h.actor_id FROM project_revisions h JOIN projects p ON p.id=h.project_id WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", false)+" AND ($3::bigint=0 OR h.revision<$3) ORDER BY h.revision DESC LIMIT $4", id, user, before, limit+1)
	if err != nil {
		return page, err
	}
	defer cleanup.Close(rows)
	for rows.Next() {
		var value api.ProjectRevisionSummary
		if err = rows.Scan(&value.ProjectID, &value.Revision, &value.Name, &value.Status, &value.CreatedAt, &value.ActorID); err != nil {
			return page, err
		}
		page.Items = append(page.Items, value)
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		cursor := page.Items[limit-1].Revision
		page.NextBefore = &cursor
	}
	return page, nil
}

func (r *projectRepository) GetRevision(ctx context.Context, id, user string, revision int64) (*api.ProjectRevision, error) {
	return scanRevision(r.db.QueryRowContext(ctx, "SELECT "+historyFields+" FROM project_revisions h JOIN projects p ON p.id=h.project_id WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", false)+" AND h.revision=$3", id, user, revision))
}

func updateProjectTx(ctx context.Context, tx *sql.Tx, p *Project, actor string) error {
	var topology any
	if len(p.Topology) > 0 {
		topology = p.Topology
	}
	err := tx.QueryRowContext(ctx, "UPDATE projects p SET name=$3,description=$4,topology=$5,status=$6,updated_at=now() WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" AND p.revision=$7 RETURNING revision,updated_at", p.ID, actor, p.Name, p.Description, topology, p.Status, p.Revision).Scan(&p.Revision, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	return err
}

func (r *projectRepository) RestoreRevision(ctx context.Context, id, user string, revision, expected int64) (*Project, error) {
	tx, err := actorTransaction(ctx, r.db, user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Rollback(tx)
	p, err := scan(tx.QueryRowContext(ctx, "SELECT "+fields+" FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" FOR UPDATE", id, user))
	if err != nil {
		return nil, err
	}
	if p == nil || p.Revision != expected {
		return nil, ErrConflict
	}
	old, err := scanRevision(tx.QueryRowContext(ctx, "SELECT "+historyFields+" FROM project_revisions h WHERE h.project_id=$1 AND h.revision=$2", id, revision))
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, ErrRevisionNotFound
	}
	graph := old.Topology
	if len(graph) == 0 {
		graph = []byte("null")
	}
	if err = api.ValidateJSON("StoredTopology", graph); err != nil {
		return nil, ErrInvalidRevision
	}
	// Restore content only. Never restore old ownership or membership.
	p.Name, p.Description, p.Status, p.Topology = old.Name, old.Description, old.Status, old.Topology
	if err = updateProjectTx(ctx, tx, p, user); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return p, nil
}
