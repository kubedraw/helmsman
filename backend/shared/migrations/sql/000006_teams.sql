CREATE TABLE teams (
 id UUID PRIMARY KEY, name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 255),
 owner_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE team_members (
 team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 role TEXT NOT NULL CHECK (role IN ('owner','admin','editor','viewer')),
 joined_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY(team_id,user_id)
);
CREATE UNIQUE INDEX team_one_owner ON team_members(team_id) WHERE role='owner';
CREATE INDEX team_members_user ON team_members(user_id,team_id);
ALTER TABLE projects ADD COLUMN team_id UUID REFERENCES teams(id) ON DELETE RESTRICT;
ALTER TABLE jobs ADD COLUMN team_id UUID REFERENCES teams(id) ON DELETE RESTRICT;
