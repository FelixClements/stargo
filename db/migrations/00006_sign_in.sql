-- +goose Up
-- How people get in. Only core can read these tables: in the transaction of a team they are empty.

-- An account at the provider of single sign-on. The issuer and the subject identify it, never the
-- email address: somebody who controls an address at one place could otherwise take over an account.
CREATE TABLE identities (
    issuer         text NOT NULL,
    subject        text NOT NULL,
    user_id        uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- In the form that the app uses, to compare it. Empty when the address cannot have that form.
    email          text CHECK (email = lower(email)),
    -- Whether the provider checked the address. Empty when it does not tell.
    email_verified boolean,
    -- The provider says that this person is an administrator. Every sign-in updates it.
    is_admin       boolean NOT NULL,
    PRIMARY KEY (issuer, subject)
);
CREATE INDEX identities_user_id ON identities (user_id);
CREATE INDEX identities_email ON identities (email);

-- An account with an email address and a password. Its address is always checked.
CREATE TABLE passwords (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    email      text NOT NULL UNIQUE CHECK (email = lower(email)),
    hash       text NOT NULL,
    changed_at timestamptz NOT NULL
);

-- Administrators that this app itself knows, next to those of the provider.
CREATE TABLE administrators (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL
);

CREATE TABLE sessions (
    -- SHA-256 of the cookie value, so a stolen database contains no usable sessions.
    token_hash bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    seen_at    timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- A link in an email with which somebody chooses a password. It exists for every address that
-- somebody typed, also without an account: only the job that sends the email finds that out.
CREATE TABLE email_links (
    id         uuid PRIMARY KEY,
    email      text NOT NULL CHECK (email = lower(email)),
    purpose    text NOT NULL CHECK (purpose IN ('sign-up', 'administrator', 'reset')),
    -- SHA-256 of the secret in the link. Empty until the email is sent.
    token_hash bytea UNIQUE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX email_links_email ON email_links (email);
CREATE INDEX email_links_expires_at ON email_links (expires_at);

CREATE TABLE invitations (
    id         uuid PRIMARY KEY,
    team_id    uuid NOT NULL,
    email      text NOT NULL CHECK (email = lower(email)),
    role       text NOT NULL CHECK (role IN ('owner', 'manager', 'member')),
    invited_by uuid NOT NULL,
    token_hash bytea UNIQUE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    UNIQUE (team_id, email),
    -- Somebody who leaves the team takes their invitations along.
    FOREIGN KEY (team_id, invited_by) REFERENCES team_members ON DELETE CASCADE
);
CREATE INDEX invitations_invited_by ON invitations (team_id, invited_by);
CREATE INDEX invitations_expires_at ON invitations (expires_at);

-- How often somebody tried something. The key is a hash of what is counted, such as an address.
CREATE TABLE attempts (
    key       bytea PRIMARY KEY,
    count     integer NOT NULL,
    resets_at timestamptz NOT NULL
);
CREATE INDEX attempts_resets_at ON attempts (resets_at);

ALTER TABLE identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE passwords ENABLE ROW LEVEL SECURITY;
ALTER TABLE administrators ENABLE ROW LEVEL SECURITY;
ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE attempts ENABLE ROW LEVEL SECURITY;
CREATE POLICY core ON identities USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON passwords USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON administrators USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON sessions USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON email_links USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON invitations USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON attempts USING (app_core()) WITH CHECK (app_core());

-- +goose Down
DROP TABLE attempts, invitations, email_links, sessions, administrators, passwords, identities;
