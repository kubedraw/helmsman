ALTER TABLE users ADD COLUMN session_version BIGINT NOT NULL DEFAULT 1 CHECK (session_version > 0);

-- Invalidate sessions even when credentials are changed directly by an operator.
CREATE FUNCTION invalidate_user_sessions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.session_version < OLD.session_version THEN
  RAISE EXCEPTION 'session version cannot decrease';
 END IF;
 IF NEW.role IS DISTINCT FROM OLD.role OR NEW.password IS DISTINCT FROM OLD.password OR NEW.email IS DISTINCT FROM OLD.email THEN
  NEW.session_version := GREATEST(NEW.session_version, OLD.session_version + 1);
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER user_session_invalidation BEFORE UPDATE ON users
 FOR EACH ROW EXECUTE FUNCTION invalidate_user_sessions();
