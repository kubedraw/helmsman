// Package testutil creates disposable PostgreSQL schemas for integration tests.
package testutil

import (
	"context"
	"database/sql"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/lib/pq"
	"net/url"
	"strings"
	"testing"
)

func Database(t testing.TB) *sql.DB {
	t.Helper()
	var settings struct {
		DSN string `env:"HELMSMAN_TEST_DATABASE_URL"`
	}
	if err := envconfig.Read(&settings); err != nil {
		t.Fatal(err)
	}
	dsn := settings.DSN
	if dsn == "" {
		t.Skip("HELMSMAN_TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid PostgreSQL test URL")
	}
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_isolated_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = root.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE"); err != nil {
			t.Error(err)
		}
		cleanup.Close(root)
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(12)
	t.Cleanup(func() { cleanup.Close(db) })
	if err = migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}
