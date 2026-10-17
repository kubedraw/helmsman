ALTER TABLE jobs ADD COLUMN phase TEXT NOT NULL DEFAULT 'plan' CHECK(phase IN ('plan','execute'));
ALTER TABLE jobs ADD COLUMN deadline_at TIMESTAMPTZ;
ALTER TABLE jobs ADD COLUMN log_bytes BIGINT NOT NULL DEFAULT 0;
CREATE TABLE job_tasks (
 id UUID PRIMARY KEY, job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
 ordinal INTEGER NOT NULL, step_id TEXT NOT NULL, node_id TEXT NOT NULL,
 host TEXT NOT NULL, stage TEXT NOT NULL, scope TEXT NOT NULL,
 artifact_path TEXT NOT NULL, depends_on JSONB NOT NULL,
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','running','succeeded','failed','cancelled','skipped','interrupted')),
 started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ, exit_code INTEGER,
 runner_id UUID, message TEXT NOT NULL DEFAULT '',
 UNIQUE(job_id,step_id), UNIQUE(job_id,ordinal)
);
CREATE INDEX job_tasks_history ON job_tasks(job_id,ordinal);
CREATE TABLE execution_host_locks (
 host TEXT PRIMARY KEY, job_id UUID NOT NULL REFERENCES jobs(id),
 runner_id UUID NOT NULL, lease_until TIMESTAMPTZ NOT NULL
);
CREATE FUNCTION validate_execution_completion() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.mode='execution' AND NEW.status='succeeded' THEN
  IF NEW.phase<>'execute' OR NOT EXISTS(SELECT 1 FROM job_tasks WHERE job_id=NEW.id) OR
    EXISTS(SELECT 1 FROM job_tasks WHERE job_id=NEW.id AND status<>'succeeded') THEN
   RAISE EXCEPTION 'execution tasks are incomplete' USING ERRCODE='23514';
  END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER execution_completion BEFORE UPDATE OF status ON jobs FOR EACH ROW EXECUTE FUNCTION validate_execution_completion();
CREATE FUNCTION finalize_execution_tasks() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status IN ('succeeded','failed','cancelled','interrupted') AND OLD.status<>NEW.status THEN
  UPDATE job_tasks SET status=CASE WHEN status='running' THEN 'interrupted' WHEN NEW.status='cancelled' THEN 'cancelled' ELSE 'skipped' END,
    completed_at=now(),message='Job finished before this task was confirmed complete'
    WHERE job_id=NEW.id AND status IN ('pending','running');
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER execution_task_finalization AFTER UPDATE OF status ON jobs FOR EACH ROW EXECUTE FUNCTION finalize_execution_tasks();
