-- Legacy nullable metadata cannot be scanned into the API's string/time DTOs.
-- Preserve every existing non-null value and graph.
UPDATE users SET role = 'viewer' WHERE role IS NULL;
UPDATE users SET created_at = CURRENT_TIMESTAMP WHERE created_at IS NULL;
UPDATE users SET updated_at = created_at WHERE updated_at IS NULL;
ALTER TABLE users
    ALTER COLUMN role SET DEFAULT 'viewer',
    ALTER COLUMN role SET NOT NULL,
    ALTER COLUMN created_at SET NOT NULL,
    ALTER COLUMN updated_at SET NOT NULL;

UPDATE projects SET description = '' WHERE description IS NULL;
UPDATE projects SET status = 'draft' WHERE status IS NULL;
UPDATE projects SET created_at = CURRENT_TIMESTAMP WHERE created_at IS NULL;
UPDATE projects SET updated_at = created_at WHERE updated_at IS NULL;
ALTER TABLE projects
    ALTER COLUMN description SET DEFAULT '',
    ALTER COLUMN description SET NOT NULL,
    ALTER COLUMN status SET DEFAULT 'draft',
    ALTER COLUMN status SET NOT NULL,
    ALTER COLUMN created_at SET NOT NULL,
    ALTER COLUMN updated_at SET NOT NULL;
