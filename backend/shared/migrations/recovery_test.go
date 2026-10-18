package migrations_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	_ "github.com/lib/pq"
)

const recoveryUser = "00000000-0000-4000-8000-000000000001"
const recoveryProject = "00000000-0000-4000-8000-000000000002"
const recoveryTeam = "00000000-0000-4000-8000-000000000003"
const recoveryJob = "00000000-0000-4000-8000-000000000004"
const recoveryRunner = "00000000-0000-4000-8000-000000000005"

func recoveryDatabase(t *testing.T, name string) *sql.DB {
	t.Helper()
	var settings struct {
		DSN     string `env:"HELMSMAN_TEST_RECOVERY_DATABASE_URL"`
		Confirm string `env:"HELMSMAN_TEST_RECOVERY_CONFIRM"`
	}
	if err := envconfig.Read(&settings); err != nil {
		t.Fatal(err)
	}
	if settings.DSN == "" {
		t.Skip("disposable backup/restore environment required")
	}
	u, err := url.Parse(settings.DSN)
	if err != nil || u.Scheme != "postgres" || u.Path != "/"+name || settings.Confirm != "isolated-disposable-databases" {
		t.Fatal("only the disposable recovery databases are accepted")
	}
	db, err := sql.Open("postgres", settings.DSN)
	if err != nil {
		t.Fatal("open disposable recovery database")
	}
	t.Cleanup(func() { cleanup.Close(db) })
	return db
}

func TestRecoverySeedSource(t *testing.T) {
	db := recoveryDatabase(t, "helmsman_recovery_source")
	ctx := context.Background()
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	payload := []byte{0, 10, 255, 13, 0, 128}
	digest := sha256.Sum256(payload)
	statements := []string{
		"INSERT INTO users(id,email,password,role,session_version) VALUES('" + recoveryUser + "','recovery@example.test','!fixture','editor',2)",
		"INSERT INTO teams(id,name,owner_id) VALUES('" + recoveryTeam + "','Recovery team','" + recoveryUser + "')",
		"INSERT INTO team_members(team_id,user_id,role) VALUES('" + recoveryTeam + "','" + recoveryUser + "','owner')",
		"INSERT INTO projects(id,name,description,user_id,team_id,topology) VALUES('" + recoveryProject + "','Recovery project','revision one','" + recoveryUser + "','" + recoveryTeam + "','{\"nodes\":[],\"edges\":[]}')",
		"UPDATE projects SET description='revision two' WHERE id='" + recoveryProject + "'",
		"INSERT INTO templates(id,user_id,name,topology) VALUES('00000000-0000-4000-8000-000000000006','" + recoveryUser + "','Recovery template','{\"nodes\":[],\"edges\":[]}')",
		"INSERT INTO template_versions(template_id,revision,topology) SELECT id,revision,topology FROM templates",
		"INSERT INTO browser_sessions(id,user_id,session_version,expires_at) VALUES('00000000-0000-4000-8000-000000000007','" + recoveryUser + "',2,now()+interval '1 hour')",
		"INSERT INTO jobs(id,project_id,user_id,team_id,mode,status,phase,graph_revision,topology,topology_hash,timeout_seconds,runner_id,lease_until,deadline_at,next_sequence) VALUES('" + recoveryJob + "','" + recoveryProject + "','" + recoveryUser + "','" + recoveryTeam + "','execution','running','execute',2,'{\"nodes\":[],\"edges\":[]}',repeat('a',64),600,'" + recoveryRunner + "',now()-interval '1 minute',now()+interval '1 hour',1)",
		"INSERT INTO job_events(job_id,sequence,kind,message,status) VALUES('" + recoveryJob + "',1,'log','safe persisted fixture log','running')",
		"INSERT INTO job_tasks(id,job_id,ordinal,step_id,node_id,host,stage,scope,artifact_path,depends_on,status,runner_id) VALUES('00000000-0000-4000-8000-000000000008','" + recoveryJob + "',0,'prepare','node','10.188.0.10','0','host','hosts/node/prepare.sh','[]','running','" + recoveryRunner + "')",
		"INSERT INTO execution_host_locks(host,job_id,runner_id,lease_until) VALUES('10.188.0.10','" + recoveryJob + "','" + recoveryRunner + "',now()-interval '1 minute')",
	}
	statements = append(statements,
		"INSERT INTO oidc_states(state_hash,nonce,verifier,expires_at) VALUES('fixture-state','fixture-nonce','fixture-verifier',now()+interval '1 hour')",
		"INSERT INTO api_tokens(id,user_id,name,token_hash,scopes,expires_at) VALUES('00000000-0000-4000-8000-000000000011','"+recoveryUser+"','Recovery fixture','fixture-hash','[\"jobs:read\"]',now()+interval '1 hour')",
	)
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal("seed recovery fixture failed", err)
		}
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO job_artifacts(id,job_id,path,kind,mode,node_id,sha256,content) VALUES('00000000-0000-4000-8000-000000000009',$1,'binary.fixture','config','0600','node',$2,$3)", recoveryJob, hex.EncodeToString(digest[:]), payload); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO project_bundles(id,project_id,revision,project_name,created_by,topology_hash,catalog_revision,bundle_version,sha256,size,file_count,archive) VALUES('00000000-0000-4000-8000-000000000010',$1,2,'Recovery project',$2,repeat('a',64),'fixture','fixture',$3,$4,1,$5)", recoveryProject, recoveryUser, hex.EncodeToString(digest[:]), len(payload), payload); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryVerifyTarget(t *testing.T) {
	db := recoveryDatabase(t, "helmsman_recovery_target")
	ctx := context.Background()
	if err := migrations.Ready(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal("restored migration checksums changed", err)
	}
	counts := map[string]int{"users": 1, "teams": 1, "team_members": 1, "projects": 1, "project_revisions": 2, "templates": 1, "template_versions": 1, "browser_sessions": 0, "oidc_states": 0, "api_tokens": 1, "jobs": 1, "job_tasks": 1, "job_events": 1, "job_artifacts": 1, "project_bundles": 1, "execution_host_locks": 1}
	for table, want := range counts {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != want {
			t.Fatal("restored row count differs", table)
		}
	}
	var revoked bool
	var sessionVersion int
	if err := db.QueryRowContext(ctx, "SELECT revoked_at IS NOT NULL FROM api_tokens").Scan(&revoked); err != nil || !revoked {
		t.Fatal("restored API token was not revoked")
	}
	if err := db.QueryRowContext(ctx, "SELECT session_version FROM users WHERE id=$1", recoveryUser).Scan(&sessionVersion); err != nil || sessionVersion != 3 {
		t.Fatal("restored browser JWT versions were not invalidated")
	}
	var role, description string
	var revision int
	if err := db.QueryRowContext(ctx, "SELECT m.role,p.description,p.revision FROM team_members m JOIN projects p ON p.team_id=m.team_id WHERE p.id=$1 AND m.user_id=$2", recoveryProject, recoveryUser).Scan(&role, &description, &revision); err != nil || role != "owner" || description != "revision two" || revision != 2 {
		t.Fatal("restored permissions or current revision differ")
	}
	for _, table := range []string{"job_artifacts", "project_bundles"} {
		column := "content"
		if table == "project_bundles" {
			column = "archive"
		}
		var payload []byte
		var checksum string
		if err := db.QueryRowContext(ctx, "SELECT "+column+",sha256 FROM "+table).Scan(&payload, &checksum); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(payload)
		if hex.EncodeToString(digest[:]) != checksum || hex.EncodeToString(payload) != "000aff0d0080" {
			t.Fatal("binary archive changed during restore")
		}
	}
	// Recovery must not replay a previously running remote installation.
	store := &jobs.Store{DB: db}
	if err := store.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	job, err := store.Get(ctx, recoveryJob, recoveryUser)
	if err != nil || job.Status != "interrupted" || job.ResultCode != "runner_lost" {
		t.Fatal("restored expired execution was not fenced")
	}
	claimed, err := store.Claim(ctx, "execution")
	if err != nil || claimed != nil {
		t.Fatal("restored remote commands could be replayed")
	}
	var lockCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM execution_host_locks WHERE job_id=$1", recoveryJob).Scan(&lockCount); err != nil || lockCount != 1 {
		t.Fatal("uncertain remote process lost its host reservation")
	}
	if _, err := db.ExecContext(ctx, "UPDATE projects SET description='after restore' WHERE id=$1", recoveryProject); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM project_revisions WHERE project_id=$1", recoveryProject).Scan(&revision); err != nil || revision != 3 {
		t.Fatal("revision trigger did not survive restore")
	}
	var taskStatus string
	if err := db.QueryRowContext(ctx, "SELECT status FROM job_tasks WHERE job_id=$1", recoveryJob).Scan(&taskStatus); err != nil || !strings.EqualFold(taskStatus, "interrupted") {
		t.Fatal("task finalization trigger did not survive restore")
	}
	t.Log("migrations, revisions, team rights, templates, invalidated credentials, binary artifacts, events and interrupted-execution fencing survived real pg_dump/pg_restore")
}
