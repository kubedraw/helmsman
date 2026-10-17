CREATE TABLE oidc_states (
 state_hash TEXT PRIMARY KEY, nonce TEXT NOT NULL, verifier TEXT NOT NULL,
 expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX oidc_states_expiry ON oidc_states(expires_at);
CREATE TABLE oidc_identities (
 issuer TEXT NOT NULL, subject TEXT NOT NULL, user_id UUID NOT NULL REFERENCES users(id),
 PRIMARY KEY(issuer,subject)
);
