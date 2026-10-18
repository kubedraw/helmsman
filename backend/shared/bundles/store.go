package bundles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/generator"
	"github.com/kubedraw/helmsman/backend/shared/permissions"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
)

var ErrNotFound = errors.New("project, revision or bundle not found")
var ErrForbidden = errors.New("project write access required")
var ErrQuota = errors.New("project bundle limit reached")
var ErrValidation = errors.New("invalid saved topology")

type Store struct{ DB *sql.DB }

const fields = "b.id,b.project_id,b.revision,b.project_name,b.created_by,b.created_at,b.topology_hash,b.catalog_revision,b.bundle_version,b.sha256,b.size,b.file_count"

type scanner interface{ Scan(...any) error }

func scan(row scanner, extra ...any) (api.ProjectBundle, error) {
	var value api.ProjectBundle
	args := []any{&value.ID, &value.ProjectID, &value.Revision, &value.ProjectName, &value.CreatedBy, &value.CreatedAt, &value.TopologyHash, &value.CatalogRevision, &value.BundleVersion, &value.Sha256, &value.Size, &value.FileCount}
	err := row.Scan(append(args, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return value, err
}
func (s *Store) authorize(ctx context.Context, id, user string, write bool) error {
	var writable bool
	err := s.DB.QueryRowContext(ctx, "SELECT "+permissions.Predicate("p", "$2", true)+" FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", false), id, user).Scan(&writable)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if write && !writable {
		return ErrForbidden
	}
	return nil
}
func (s *Store) Create(ctx context.Context, project, user string, revision int64) (api.ProjectBundle, []api.FieldError, error) {
	var empty api.ProjectBundle
	if err := s.authorize(ctx, project, user, true); err != nil {
		return empty, nil, err
	}
	var raw []byte
	var name string
	err := s.DB.QueryRowContext(ctx, "SELECT h.topology,h.name FROM project_revisions h JOIN projects p ON p.id=h.project_id WHERE h.project_id=$1 AND h.revision=$3 AND "+permissions.Predicate("p", "$2", true), project, user, revision).Scan(&raw, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, nil, ErrNotFound
	}
	if err != nil {
		return empty, nil, err
	}
	if err = api.ValidateJSON("Topology", raw); err != nil {
		return empty, nil, ErrValidation
	}
	var graph api.Topology
	if err = json.Unmarshal(raw, &graph); err != nil {
		return empty, nil, ErrValidation
	}
	result := analysis.Analyze(&graph)
	if !result.Valid {
		return empty, result.Errors, ErrValidation
	}
	generated, issues, err := generator.GenerateProject(graph, result, api.BundleProjectRef{ID: project, Revision: revision})
	if len(issues) > 0 {
		return empty, issues, ErrValidation
	}
	if err != nil {
		return empty, nil, err
	}
	content, err := archive(generated)
	if err != nil {
		return empty, nil, err
	}
	if err = ctx.Err(); err != nil {
		return empty, nil, err
	}
	// Generation is outside the lock. Recheck live access and quota before committing.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return empty, nil, err
	}
	defer cleanup.Rollback(tx)
	var id string
	err = tx.QueryRowContext(ctx, "SELECT p.id FROM projects p WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", true)+" FOR UPDATE", project, user).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, nil, ErrNotFound
	}
	if err != nil {
		return empty, nil, err
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM project_bundles WHERE project_id=$1", project).Scan(&count); err != nil {
		return empty, nil, err
	}
	if count >= MaxBundles {
		return empty, nil, ErrQuota
	}
	value, err := scan(tx.QueryRowContext(ctx, "INSERT INTO project_bundles AS b(id,project_id,revision,project_name,created_by,topology_hash,catalog_revision,bundle_version,sha256,size,file_count,archive) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING "+fields, uuid.NewString(), project, revision, name, user, generated.TopologyHash, generated.CatalogRevision, generated.BundleVersion, checksum(content), len(content), len(generated.Artifacts), content))
	if err != nil {
		return empty, nil, err
	}
	if err = tx.Commit(); err != nil {
		return empty, nil, err
	}
	return value, nil, nil
}
func (s *Store) List(ctx context.Context, project, user string) ([]api.ProjectBundle, error) {
	if err := s.authorize(ctx, project, user, false); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT "+fields+" FROM project_bundles b JOIN projects p ON p.id=b.project_id WHERE p.id=$1 AND "+permissions.Predicate("p", "$2", false)+" ORDER BY b.created_at DESC,b.id DESC LIMIT 50", project, user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	items := []api.ProjectBundle{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (s *Store) Get(ctx context.Context, id, user string) (api.ProjectBundle, error) {
	return scan(s.DB.QueryRowContext(ctx, "SELECT "+fields+" FROM project_bundles b JOIN projects p ON p.id=b.project_id WHERE b.id=$1 AND "+permissions.Predicate("p", "$2", false), id, user))
}
func (s *Store) Download(ctx context.Context, id, user string) (api.ProjectBundle, []byte, error) {
	// Metadata and bytes use one snapshot of the same access-controlled row.
	var body []byte
	value, err := scan(s.DB.QueryRowContext(ctx, "SELECT "+fields+",b.archive FROM project_bundles b JOIN projects p ON p.id=b.project_id WHERE b.id=$1 AND "+permissions.Predicate("p", "$2", false), id, user), &body)
	if err != nil {
		return value, nil, err
	}
	if int64(len(body)) != value.Size || checksum(body) != value.Sha256 {
		return value, nil, errors.New("stored archive checksum mismatch")
	}
	return value, body, nil
}
func (s *Store) Delete(ctx context.Context, id, user string) error {
	value, err := s.Get(ctx, id, user)
	if err != nil {
		return err
	}
	if err = s.authorize(ctx, value.ProjectID, user, true); err != nil {
		return err
	}
	result, err := s.DB.ExecContext(ctx, "DELETE FROM project_bundles b USING projects p WHERE b.id=$1 AND b.project_id=p.id AND "+permissions.Predicate("p", "$2", true), id, user)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrNotFound
	}
	return err
}
