package teams

import (
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
)

var ErrNotFound = errors.New("team or member not found")
var ErrForbidden = errors.New("insufficient team permissions")
var ErrQuota = errors.New("team quota exceeded")

type Store struct{ DB *sql.DB }

func (s *Store) Create(ctx context.Context, user, name string) (api.Team, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return api.Team{}, err
	}
	defer cleanup.Rollback(tx)
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,2))", user); err != nil {
		return api.Team{}, err
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM teams WHERE owner_id=$1", user).Scan(&count); err != nil {
		return api.Team{}, err
	}
	if count >= 25 {
		return api.Team{}, ErrQuota
	}
	t := api.Team{ID: uuid.NewString(), Name: name, OwnerID: user, Role: "owner"}
	if err = tx.QueryRowContext(ctx, "INSERT INTO teams(id,name,owner_id) SELECT $1,$2,$3 WHERE EXISTS(SELECT 1 FROM users WHERE id=$3 AND role IN ('editor','admin')) RETURNING created_at", t.ID, name, user).Scan(&t.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return t, ErrForbidden
		}
		return t, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO team_members(team_id,user_id,role) VALUES($1,$2,'owner')", t.ID, user); err != nil {
		return t, err
	}
	return t, tx.Commit()
}
func (s *Store) List(ctx context.Context, user string) ([]api.Team, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT t.id,t.name,t.owner_id,m.role,t.created_at FROM teams t JOIN team_members m ON m.team_id=t.id WHERE m.user_id=$1 ORDER BY t.created_at DESC LIMIT 100", user)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	items := []api.Team{}
	for rows.Next() {
		var t api.Team
		if err = rows.Scan(&t.ID, &t.Name, &t.OwnerID, &t.Role, &t.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}
func (s *Store) Members(ctx context.Context, team, user string) ([]api.TeamMember, error) {
	var role string
	err := s.DB.QueryRowContext(ctx, "SELECT role FROM team_members WHERE team_id=$1 AND user_id=$2", team, user).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT m.user_id,u.email,m.role,m.joined_at FROM team_members m JOIN users u ON u.id=m.user_id WHERE m.team_id=$1 ORDER BY m.joined_at,m.user_id", team)
	if err != nil {
		return nil, err
	}
	defer cleanup.Close(rows)
	items := []api.TeamMember{}
	for rows.Next() {
		var m api.TeamMember
		if err = rows.Scan(&m.UserID, &m.Email, &m.Role, &m.JoinedAt); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// Membership changes are serialized by team. Admins can only manage editors/viewers;
// only an owner can grant or revoke admin. The owner cannot be removed or demoted.
func (s *Store) Change(ctx context.Context, team, actor, email, role string, remove bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer cleanup.Rollback(tx)
	var id string
	err = tx.QueryRowContext(ctx, "SELECT t.id FROM teams t JOIN team_members m ON m.team_id=t.id WHERE t.id=$1 AND m.user_id=$2 FOR UPDATE OF t", team, actor).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var actorRole string
	if err = tx.QueryRowContext(ctx, "SELECT role FROM team_members WHERE team_id=$1 AND user_id=$2", team, actor).Scan(&actorRole); err != nil {
		return err
	}
	if actorRole != "owner" && actorRole != "admin" {
		return ErrForbidden
	}
	var target string
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE email=$1", email).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var old string
	err = tx.QueryRowContext(ctx, "SELECT role FROM team_members WHERE team_id=$1 AND user_id=$2", team, target).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if old == "owner" || role == "owner" {
		return ErrForbidden
	}
	if actorRole == "admin" && (old == "admin" || role == "admin") {
		return ErrForbidden
	}
	if remove {
		if old == "" {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM team_members WHERE team_id=$1 AND user_id=$2", team, target)
	} else {
		if role != "admin" && role != "editor" && role != "viewer" {
			return ErrForbidden
		}
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM team_members WHERE team_id=$1", team).Scan(&count); err != nil {
			return err
		}
		if count >= 100 && old == "" {
			return ErrQuota
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO team_members(team_id,user_id,role) VALUES($1,$2,$3) ON CONFLICT(team_id,user_id) DO UPDATE SET role=EXCLUDED.role", team, target, role)
	}
	if err != nil {
		return err
	}
	if remove || role == "viewer" {
		_, err = tx.ExecContext(ctx, "WITH affected AS (UPDATE jobs SET cancel_requested=true,status=CASE WHEN status='queued' THEN 'cancelled' ELSE status END,result_code=CASE WHEN status='queued' THEN 'authorization_revoked' ELSE result_code END,completed_at=CASE WHEN status='queued' THEN now() ELSE completed_at END,next_sequence=next_sequence+1 WHERE team_id=$1 AND user_id=$2 AND status IN ('queued','running') RETURNING id,next_sequence,status) INSERT INTO job_events(job_id,sequence,kind,message,status) SELECT id,next_sequence,'status','Team run permission revoked',status FROM affected", team, target)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
