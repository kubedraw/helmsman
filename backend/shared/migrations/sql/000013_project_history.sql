CREATE TABLE project_revisions (
 project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 revision BIGINT NOT NULL CHECK (revision > 0),
 name VARCHAR(255) NOT NULL,
 description TEXT NOT NULL,
 topology JSONB,
 status VARCHAR(50) NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 actor_id UUID,
 PRIMARY KEY (project_id,revision)
);
-- Serialize the initial snapshot with project writes until this migration commits.
LOCK TABLE projects IN SHARE ROW EXCLUSIVE MODE;
INSERT INTO project_revisions(project_id,revision,name,description,topology,status)
 SELECT id,revision,name,description,topology,status FROM projects;

CREATE FUNCTION helmsman_capture_project_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP = 'INSERT' OR NEW.revision IS DISTINCT FROM OLD.revision THEN
  INSERT INTO project_revisions(project_id,revision,name,description,topology,status,actor_id)
   VALUES(NEW.id,NEW.revision,NEW.name,NEW.description,NEW.topology,NEW.status,
    NULLIF(current_setting('helmsman.actor_id',true),'')::uuid);
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER project_history AFTER INSERT OR UPDATE ON projects
 FOR EACH ROW EXECUTE FUNCTION helmsman_capture_project_revision();
