-- +goose Up
CREATE TABLE users (
    id         uuid PRIMARY KEY,
    issuer     text NOT NULL,
    subject    text NOT NULL,
    email      text NOT NULL,
    name       text NOT NULL,
    is_admin   boolean NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    -- The provider's issuer and subject identify a user. An email address can change.
    UNIQUE (issuer, subject)
);

CREATE INDEX users_email ON users (lower(email));

CREATE TABLE sessions (
    -- SHA-256 of the cookie value, so a stolen database contains no usable sessions.
    token_hash bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- +goose Down
DROP TABLE sessions;
DROP TABLE users;
