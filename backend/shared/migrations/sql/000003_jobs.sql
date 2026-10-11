ALTER TABLE projects ADD COLUMN revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0);
CREATE FUNCTION helmsman_project_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.topology IS DISTINCT FROM OLD.topology THEN NEW.revision := OLD.revision + 1;
 ELSE NEW.revision := OLD.revision; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER project_revision BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION helmsman_project_revision();
CREATE TABLE jobs (
 id UUID PRIMARY KEY, project_id UUID NOT NULL,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 mode TEXT NOT NULL CHECK (mode IN ('simulation','execution')),
 status TEXT NOT NULL CHECK (status IN ('queued','running','succeeded','failed','cancelled','interrupted')),
 graph_revision BIGINT NOT NULL, topology JSONB NOT NULL, topology_hash TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ,
 cancel_requested BOOLEAN NOT NULL DEFAULT FALSE, error TEXT NOT NULL DEFAULT '',
 result_code TEXT NOT NULL DEFAULT '', next_sequence BIGINT NOT NULL DEFAULT 0,
 runner_id UUID, lease_until TIMESTAMPTZ, timeout_seconds INTEGER NOT NULL CHECK (timeout_seconds BETWEEN 10 AND 7200)
);
CREATE UNIQUE INDEX jobs_one_active_project ON jobs(project_id) WHERE status IN ('queued','running');
CREATE INDEX jobs_owner_history ON jobs(user_id,created_at DESC,id);
CREATE INDEX jobs_queue ON jobs(created_at) WHERE status='queued';
CREATE TABLE job_events (
 job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE, sequence BIGINT NOT NULL,
 kind TEXT NOT NULL, message TEXT NOT NULL, step_id TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(job_id,sequence)
);
