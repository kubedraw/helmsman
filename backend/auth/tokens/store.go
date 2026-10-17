package tokens

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"strings"
	"time"
)

var ErrNotFound = errors.New("API token not found")
var ErrInvalid = errors.New("invalid token settings")
var ErrQuota = errors.New("token quota exceeded")

type Store struct{ DB *sql.DB }
type Metadata = api.APITokenMetadata

func (s *Store) Create(ctx context.Context, user, name string, scopes []string, expiry time.Time) (Metadata, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || len(scopes) == 0 || len(scopes) > len(auth.AllowedScopes) || time.Until(expiry) < time.Minute || time.Until(expiry) > 90*24*time.Hour {
		return Metadata{}, "", ErrInvalid
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if !auth.ValidScope(scope) || seen[scope] {
			return Metadata{}, "", ErrInvalid
		}
		seen[scope] = true
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Metadata{}, "", e
	}
	defer cleanup.Rollback(tx)
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", user); e != nil {
		return Metadata{}, "", e
	}
	var count int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM api_tokens WHERE user_id=$1 AND revoked_at IS NULL AND expires_at>now()", user).Scan(&count); e != nil {
		return Metadata{}, "", e
	}
	if count >= 100 {
		return Metadata{}, "", ErrQuota
	}
	id := uuid.NewString()
	secret := make([]byte, 32)
	if _, e = rand.Read(secret); e != nil {
		return Metadata{}, "", e
	}
	raw := "hm_" + id + "_" + base64.RawURLEncoding.EncodeToString(secret)
	encoded, _ := json.Marshal(scopes)
	m := Metadata{ID: id, Name: name, Scopes: scopes, ExpiresAt: expiry}
	e = tx.QueryRowContext(ctx, "INSERT INTO api_tokens(id,user_id,name,token_hash,scopes,expires_at) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at", id, user, name, auth.TokenHash(raw), encoded, expiry).Scan(&m.CreatedAt)
	if e != nil {
		return Metadata{}, "", e
	}
	return m, raw, tx.Commit()
}
func (s *Store) List(ctx context.Context, user string) ([]Metadata, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT id,name,scopes,expires_at,created_at,last_used_at,revoked_at FROM api_tokens WHERE user_id=$1 ORDER BY created_at DESC LIMIT 200", user)
	if e != nil {
		return nil, e
	}
	defer cleanup.Close(rows)
	items := []Metadata{}
	for rows.Next() {
		var m Metadata
		var b []byte
		if e = rows.Scan(&m.ID, &m.Name, &b, &m.ExpiresAt, &m.CreatedAt, &m.LastUsedAt, &m.RevokedAt); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &m.Scopes); e != nil {
			return nil, e
		}
		items = append(items, m)
	}
	return items, rows.Err()
}
func (s *Store) Revoke(ctx context.Context, user, id string) error {
	res, e := s.DB.ExecContext(ctx, "UPDATE api_tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE id=$1 AND user_id=$2", id, user)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Store) Resolve(ctx context.Context, raw, issuer, audience string) (*auth.Claims, error) {
	parts := strings.SplitN(raw, "_", 3)
	if len(parts) != 3 || parts[0] != "hm" || len(parts[2]) != 43 {
		return nil, ErrNotFound
	}
	id, e := uuid.Parse(parts[1])
	if e != nil || id == uuid.Nil {
		return nil, ErrNotFound
	}
	var c auth.Claims
	var stored string
	var b []byte
	var expiry time.Time
	e = s.DB.QueryRowContext(ctx, "SELECT t.token_hash,t.scopes,t.expires_at,u.id,u.email,u.role FROM api_tokens t JOIN users u ON u.id=t.user_id WHERE t.id=$1 AND revoked_at IS NULL AND expires_at>now()", id).Scan(&stored, &b, &expiry, &c.UserID, &c.Email, &c.Role)
	if e != nil || subtle.ConstantTimeCompare([]byte(stored), []byte(auth.TokenHash(raw))) != 1 {
		return nil, ErrNotFound
	}
	if !auth.ValidRole(c.Role) {
		return nil, ErrNotFound
	}
	if e = json.Unmarshal(b, &c.Scopes); e != nil {
		return nil, e
	}
	c.APITokenID = id.String()
	now := time.Now()
	end := now.Add(time.Minute)
	if expiry.Before(end) {
		end = expiry
	}
	c.RegisteredClaims = jwt.RegisteredClaims{Issuer: issuer, Subject: c.UserID, Audience: jwt.ClaimStrings{audience}, ExpiresAt: jwt.NewNumericDate(end), IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now)}
	_, e = s.DB.ExecContext(ctx, "UPDATE api_tokens SET last_used_at=now() WHERE id=$1 AND (last_used_at IS NULL OR last_used_at<now()-interval '1 minute')", id)
	if e != nil {
		return nil, fmt.Errorf("token usage: %w", e)
	}
	return &c, nil
}
