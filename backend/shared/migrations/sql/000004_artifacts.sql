CREATE TABLE job_results (
 job_id UUID PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
 analysis JSONB NOT NULL, bundle JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE job_artifacts (
 id UUID PRIMARY KEY, job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
 path TEXT NOT NULL, kind TEXT NOT NULL, mode TEXT NOT NULL, node_id TEXT NOT NULL,
 sha256 TEXT NOT NULL, content BYTEA NOT NULL, UNIQUE(job_id,path)
);
CREATE INDEX job_artifacts_job ON job_artifacts(job_id,path);
