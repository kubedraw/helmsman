CREATE TABLE templates (
 id UUID PRIMARY KEY, user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 255),
 description TEXT NOT NULL DEFAULT '', revision BIGINT NOT NULL DEFAULT 1,
 topology JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE(user_id,name)
);
CREATE TABLE template_versions (
 template_id UUID NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
 revision BIGINT NOT NULL, topology JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(template_id,revision)
);
