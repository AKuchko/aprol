-- +goose Up
CREATE TABLE aprol.users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username text NOT NULL UNIQUE,
    role text NOT NULL DEFAULT 'admin' CHECK (role = 'admin'),
    password_salt bytea NOT NULL,
    password_hash bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX one_admin ON aprol.users (role) WHERE role = 'admin';

CREATE TABLE aprol.sessions (
    token_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES aprol.users(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_expiry ON aprol.sessions (expires_at);

-- +goose Down
DROP TABLE aprol.sessions;
DROP TABLE aprol.users;
