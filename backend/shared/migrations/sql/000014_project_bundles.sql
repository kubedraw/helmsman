CREATE TABLE project_bundles (
 id UUID PRIMARY KEY,
 project_id UUID NOT NULL,
 revision BIGINT NOT NULL,
 project_name VARCHAR(255) NOT NULL,
 created_by UUID NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 topology_hash TEXT NOT NULL CHECK (topology_hash ~ '^[a-f0-9]{64}$'),
 catalog_revision TEXT NOT NULL,
 bundle_version TEXT NOT NULL,
 sha256 TEXT NOT NULL CHECK (sha256 ~ '^[a-f0-9]{64}$'),
 size BIGINT NOT NULL CHECK (size > 0 AND size <= 50331648),
 file_count INTEGER NOT NULL CHECK (file_count > 0 AND file_count <= 10000),
 archive BYTEA NOT NULL CHECK (octet_length(archive) = size),
 FOREIGN KEY(project_id,revision) REFERENCES project_revisions(project_id,revision) ON DELETE CASCADE
);
CREATE INDEX project_bundles_history ON project_bundles(project_id,created_at DESC,id DESC);
