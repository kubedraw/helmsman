-- Keep the existing counter and include metadata in optimistic concurrency.
CREATE OR REPLACE FUNCTION helmsman_project_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.name, NEW.description, NEW.topology, NEW.status, NEW.team_id, NEW.user_id)
    IS DISTINCT FROM
    (OLD.name, OLD.description, OLD.topology, OLD.status, OLD.team_id, OLD.user_id)
 THEN NEW.revision := OLD.revision + 1;
 ELSE NEW.revision := OLD.revision;
 END IF;
 RETURN NEW;
END $$;
