package sessions

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/config"
)

var ErrInactive = errors.New("account changed during sign in")
var ErrQuota = errors.New("browser session quota exceeded")

type Store struct{ DB *sql.DB }

func (s *Store) Start(ctx context.Context, cfg *config.Config, user, email, role string, version int64, previous string) (string, *auth.Claims, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer cleanup.Rollback(tx)
	var current int64
	err = tx.QueryRowContext(ctx, "SELECT session_version FROM users WHERE id=$1 FOR UPDATE", user).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) || err == nil && current != version {
		return "", nil, ErrInactive
	}
	if err != nil {
		return "", nil, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM browser_sessions WHERE user_id=$1 AND (expires_at<=now() OR session_version<>$2)", user, version); err != nil {
		return "", nil, err
	}
	if old, e := auth.ParseToken(previous, cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience); e == nil && old.ID != "" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM browser_sessions WHERE id=$1", old.ID); err != nil {
			return "", nil, err
		}
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM browser_sessions WHERE user_id=$1", user).Scan(&count); err != nil {
		return "", nil, err
	}
	if count >= 20 {
		return "", nil, ErrQuota
	}
	id := uuid.NewString()
	raw, err := auth.IssueBrowserToken(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, user, email, role, cfg.JWTExpiry, version, id)
	if err != nil {
		return "", nil, err
	}
	claims, err := auth.ParseToken(raw, cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)
	if err != nil {
		return "", nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO browser_sessions(id,user_id,session_version,expires_at) VALUES($1,$2,$3,$4)", id, user, version, claims.ExpiresAt.Time); err != nil {
		return "", nil, err
	}
	if err = tx.Commit(); err != nil {
		return "", nil, err
	}
	return raw, claims, nil
}
func (s *Store) Revoke(ctx context.Context, user, id string) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM browser_sessions WHERE id=$1 AND user_id=$2", id, user)
	return err
}
