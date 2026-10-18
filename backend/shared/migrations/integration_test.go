package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("HELMSMAN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HELMSMAN_TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		t.Fatal("test database must be a PostgreSQL URL")
	}
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	schema := "test_migrations_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := root.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestPostgresFreshDatabaseConcurrentStartupAndRestart(t *testing.T) {
	db := testDatabase(t)
	var group sync.WaitGroup
	results := make(chan error, 6)
	for i := 0; i < 6; i++ {
		group.Add(1)
		go func() { defer group.Done(); results <- Apply(context.Background(), db) }()
	}
	group.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM helmsman_schema_migrations").Scan(&count); err != nil || count != 14 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	if _, err := db.Exec("INSERT INTO users (email,password) VALUES ('fresh@example.com','test-hash')"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects (name,user_id) SELECT 'fresh',id FROM users"); err != nil {
		t.Fatal(err)
	}
	var description, status string
	if err := db.QueryRow("SELECT description,status FROM projects").Scan(&description, &status); err != nil || description != "" || status != "draft" {
		t.Fatalf("defaults failed: %v", err)
	}
}

func TestPostgresAdoptsLegacyRowsWithoutLosingGraph(t *testing.T) {
	db := testDatabase(t)
	initial, err := scripts.ReadFile("sql/000001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(initial)); err != nil {
		t.Fatal(err)
	}
	user, project := uuid.NewString(), uuid.NewString()
	graph := "{\"nodes\":[{\"id\":\"cp\",\"type\":\"control-plane\",\"name\":\"cp\"}],\"edges\":[]}"
	if _, err := db.Exec("INSERT INTO users (id,email,password,role,created_at,updated_at) VALUES ($1,'legacy@example.com','unchanged-hash','editor',NULL,NULL)", user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects (id,name,user_id,description,topology,status,created_at,updated_at) VALUES ($1,'legacy',$2,NULL,$3,NULL,NULL,NULL)", project, user, graph); err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var id, name, owner, description, status, stored, role, password string
	var created, updated time.Time
	if err := db.QueryRow("SELECT id,name,user_id,description,status,topology,created_at,updated_at FROM projects").Scan(&id, &name, &owner, &description, &status, &stored, &created, &updated); err != nil {
		t.Fatal(err)
	}
	if id != project || owner != user || name != "legacy" || description != "" || status != "draft" || created.IsZero() || updated.IsZero() {
		t.Fatal("legacy project data changed or stayed unreadable")
	}
	var actual, original interface{}
	if err := json.Unmarshal([]byte(stored), &actual); err != nil {
		t.Error(err)
	}
	if err := json.Unmarshal([]byte(graph), &original); err != nil {
		t.Error(err)
	}
	actualJSON, _ := json.Marshal(actual)
	originalJSON, _ := json.Marshal(original)
	if string(actualJSON) != string(originalJSON) {
		t.Fatal("legacy topology changed")
	}
	var sessionVersion int64
	if err := db.QueryRow("SELECT role,password,session_version FROM users").Scan(&role, &password, &sessionVersion); err != nil || role != "editor" || password != "unchanged-hash" || sessionVersion != 2 {
		t.Fatal("legacy credentials changed")
	}
}

func TestPostgresMigrationFailureRollsBackAndReleasesLock(t *testing.T) {
	db := testDatabase(t)
	source := fstest.MapFS{
		"sql/000001_probe.sql":   {Data: []byte("CREATE TABLE rollback_probe (id INT);")},
		"sql/000002_failure.sql": {Data: []byte("SELECT 1 / 0;")},
	}
	if err := apply(context.Background(), db, source); err == nil {
		t.Fatal("bad migration succeeded")
	}
	for _, table := range []string{"rollback_probe", "helmsman_schema_migrations"} {
		var name sql.NullString
		if err := db.QueryRow("SELECT to_regclass($1)::text", table).Scan(&name); err != nil || name.Valid {
			t.Fatalf("partial schema committed: %s", table)
		}
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
}

func TestPostgresRejectsChangedHistoryAndOlderBuilds(t *testing.T) {
	for _, statement := range []string{
		"UPDATE helmsman_schema_migrations SET checksum='changed' WHERE version=1",
		"INSERT INTO helmsman_schema_migrations (version,name,checksum) VALUES (999,'999999_future.sql','future')",
	} {
		t.Run(statement, func(t *testing.T) {
			db := testDatabase(t)
			if err := Apply(context.Background(), db); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(statement); err != nil {
				t.Fatal(err)
			}
			if err := Apply(context.Background(), db); err == nil {
				t.Fatal("incompatible schema was accepted")
			}
		})
	}
}

func TestPostgresCanceledLockWaitDoesNotApplySchema(t *testing.T) {
	db := testDatabase(t)
	holder, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback() }()
	if _, err := holder.Exec("SELECT pg_advisory_xact_lock($1)", advisoryLockID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := Apply(ctx, db); err == nil || ctx.Err() == nil {
		t.Fatal("migration ignored cancellation")
	}
	if err := holder.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresProjectRevisionUpgradePreservesExistingData(t *testing.T) {
	db := testDatabase(t)
	previous := fstest.MapFS{}
	for _, migration := range mustLoadProjectMigrations(t) {
		if migration.version < 12 {
			previous["sql/"+migration.name] = &fstest.MapFile{Data: []byte(migration.sql)}
		}
	}
	if err := apply(context.Background(), db, previous); err != nil {
		t.Fatal(err)
	}
	user, project := uuid.NewString(), uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'upgrade@example.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects(id,user_id,name,description,revision,topology) VALUES($1,$2,'Existing','Keep description',7,$3)", project, user, `{"nodes":[],"edges":[]}`); err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var name, description string
	var revision int64
	if err := db.QueryRow("SELECT name,description,revision FROM projects WHERE id=$1", project).Scan(&name, &description, &revision); err != nil || name != "Existing" || description != "Keep description" || revision != 7 {
		t.Fatal("upgrade lost project data", revision, err)
	}
	for i := 0; i < 2; i++ {
		if err := Apply(context.Background(), db); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.QueryRow("UPDATE projects SET description='Edited' WHERE id=$1 RETURNING revision", project).Scan(&revision); err != nil || revision != 8 {
		t.Fatal("metadata revision not upgraded", revision, err)
	}
}
func mustLoadProjectMigrations(t *testing.T) []migration {
	t.Helper()
	result, err := load(scripts)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPostgresHistoryUpgradeCapturesOnlyExistingCurrentRevision(t *testing.T) {
	db := testDatabase(t)
	previous := fstest.MapFS{}
	for _, m := range mustLoadProjectMigrations(t) {
		if m.version < 13 {
			previous["sql/"+m.name] = &fstest.MapFile{Data: []byte(m.sql)}
		}
	}
	if err := apply(context.Background(), db, previous); err != nil {
		t.Fatal(err)
	}
	user, project := uuid.NewString(), uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,email,password,role) VALUES($1,'baseline@history.test','hash','editor')", user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO projects(id,user_id,name,description,revision) VALUES($1,$2,'Existing','Keep me',7)", project, user); err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var count int
	var revision int64
	var name, description string
	var actor sql.NullString
	if err := db.QueryRow("SELECT count(*) FROM project_revisions WHERE project_id=$1", project).Scan(&count); err != nil || count != 1 {
		t.Fatal("invented history or duplicate baseline", count, err)
	}
	if err := db.QueryRow("SELECT revision,name,description,actor_id FROM project_revisions WHERE project_id=$1", project).Scan(&revision, &name, &description, &actor); err != nil || revision != 7 || name != "Existing" || description != "Keep me" || actor.Valid {
		t.Fatal("baseline changed existing data", err)
	}
	if _, err := db.Exec("UPDATE projects SET name='Next' WHERE id=$1", project); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM project_revisions WHERE project_id=$1", project).Scan(&count); err != nil || count != 2 {
		t.Fatal("new version not captured", count, err)
	}
}
