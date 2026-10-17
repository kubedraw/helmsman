// Package migrations upgrades the shared PostgreSQL schema before services start.
package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"fmt"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed sql/*.sql
var scripts embed.FS

const advisoryLockID int64 = 0x48454c4d534d414e

type migration struct {
	version             int64
	name, sql, checksum string
}

func load(source fs.FS) ([]migration, error) {
	paths, err := fs.Glob(source, "sql/*.sql")
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no database migrations")
	}
	pattern := regexp.MustCompile(`^sql/([0-9]{6})_[a-z][a-z0-9_]*\.sql$`)
	result := make([]migration, 0, len(paths))
	for index, path := range paths {
		match := pattern.FindStringSubmatch(path)
		if match == nil {
			return nil, fmt.Errorf("invalid migration filename %s", path)
		}
		version, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || version != int64(index+1) {
			return nil, fmt.Errorf("migrations must have contiguous versions starting at 1: %s", path)
		}
		content, err := fs.ReadFile(source, path)
		if err != nil {
			return nil, err
		}
		text := strings.ReplaceAll(string(content), "\r\n", "\n")
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("empty migration %s", path)
		}
		result = append(result, migration{version: version, name: strings.TrimPrefix(path, "sql/"), sql: text, checksum: fmt.Sprintf("%x", sha256.Sum256([]byte(text)))})
	}
	return result, nil
}

// Apply is safe when auth and storage start concurrently. Every pending migration
// and its history row commit together; a failure leaves the existing schema intact.
func Apply(ctx context.Context, db *sql.DB) error { return apply(ctx, db, scripts) }

func apply(ctx context.Context, db *sql.DB, source fs.FS) error {
	pending, err := load(source)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema migration: %w", err)
	}
	defer cleanup.Rollback(tx)
	for _, statement := range []string{"SET LOCAL lock_timeout = '30s'", "SET LOCAL statement_timeout = '60s'"} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("configure schema migration: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", advisoryLockID); err != nil {
		return fmt.Errorf("lock schema migration: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS helmsman_schema_migrations (
  version BIGINT PRIMARY KEY,
  name TEXT NOT NULL,
  checksum TEXT NOT NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
 )`); err != nil {
		return fmt.Errorf("create migration history: %w", err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT version, name, checksum FROM helmsman_schema_migrations ORDER BY version")
	if err != nil {
		return fmt.Errorf("read migration history: %w", err)
	}
	applied := 0
	for rows.Next() {
		var version int64
		var name, checksum string
		if err := rows.Scan(&version, &name, &checksum); err != nil {
			cleanup.Close(rows)
			return err
		}
		if applied >= len(pending) || version != pending[applied].version ||
			name != pending[applied].name || checksum != pending[applied].checksum {
			cleanup.Close(rows)
			return fmt.Errorf("database migration history differs from this build at version %d; applied migrations must not be edited", version)
		}
		applied++
	}
	err = rows.Err()
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	for _, migration := range pending[applied:] {
		if _, err := tx.ExecContext(ctx, migration.sql); err != nil {
			return fmt.Errorf("apply migration %s: %w", migration.name, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO helmsman_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)",
			migration.version, migration.name, migration.checksum); err != nil {
			return fmt.Errorf("record migration %s: %w", migration.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema migration: %w", err)
	}
	return nil
}

// Ready rejects missing migrations and a schema newer than this application.
func Ready(ctx context.Context, db *sql.DB) error {
	pending, e := load(scripts)
	if e != nil {
		return e
	}
	var count, version int
	e = db.QueryRowContext(ctx, "SELECT count(*),COALESCE(max(version),0) FROM helmsman_schema_migrations").Scan(&count, &version)
	if e != nil {
		return e
	}
	if count != len(pending) || version != len(pending) {
		return fmt.Errorf("database schema version mismatch")
	}
	return nil
}
