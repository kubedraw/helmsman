CREATE TABLE api_tokens (
 id UUID PRIMARY KEY, user_id UUID NOT NULL REFERENCES users(id),
 name VARCHAR(100) NOT NULL, token_hash TEXT UNIQUE NOT NULL,
 scopes JSONB NOT NULL, expires_at TIMESTAMPTZ NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), last_used_at TIMESTAMPTZ,
 revoked_at TIMESTAMPTZ
);
CREATE INDEX api_tokens_owner ON api_tokens(user_id,created_at);
ALTER TABLE jobs ADD COLUMN api_token_id UUID REFERENCES api_tokens(id);
CREATE FUNCTION revoke_token_jobs() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL THEN
 WITH affected AS (
 UPDATE jobs SET cancel_requested=true,
 status=CASE WHEN status='queued' THEN 'cancelled' ELSE status END,
 result_code=CASE WHEN status='queued' THEN 'credential_revoked' ELSE result_code END,
 completed_at=CASE WHEN status='queued' THEN now() ELSE completed_at END,
 next_sequence=next_sequence+1
 WHERE api_token_id=NEW.id AND status IN ('queued','running')
 RETURNING id,next_sequence,status)
 INSERT INTO job_events(job_id,sequence,kind,message,status)
 SELECT id,next_sequence,'status','API credential revoked',status FROM affected;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER api_token_revocation AFTER UPDATE OF revoked_at ON api_tokens
 FOR EACH ROW EXECUTE FUNCTION revoke_token_jobs();
