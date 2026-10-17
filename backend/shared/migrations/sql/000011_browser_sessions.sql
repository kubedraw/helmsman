CREATE TABLE browser_sessions (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 session_version BIGINT NOT NULL CHECK (session_version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX browser_sessions_user ON browser_sessions(user_id,expires_at);

-- End previously issued user JWTs when switching the browser away from localStorage.
UPDATE users SET session_version = session_version + 1;
