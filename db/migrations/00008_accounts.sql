-- +goose Up
-- Managing an account, by the person itself and by an administrator.

-- Somebody who is blocked cannot do anything. The time is in the table of users, because everything
-- that a person does for themselves first locks that record: see internal/core/users/access.go.
ALTER TABLE users ADD COLUMN blocked_at timestamptz;

-- An account has one way to sign in, for its whole life. The keys below refuse a second one.
ALTER TABLE users ADD COLUMN signs_in_with text CHECK (signs_in_with IN ('password', 'sso'));
UPDATE users SET signs_in_with = CASE WHEN id IN (SELECT user_id FROM passwords) THEN 'password' ELSE 'sso' END;
-- risky: the line before this one filled it for everybody
ALTER TABLE users ALTER COLUMN signs_in_with SET NOT NULL;
CREATE UNIQUE INDEX users_way ON users (id, signs_in_with);

ALTER TABLE passwords ADD COLUMN way text NOT NULL GENERATED ALWAYS AS ('password') STORED;
ALTER TABLE passwords DROP CONSTRAINT passwords_user_id_fkey;
ALTER TABLE passwords ADD FOREIGN KEY (user_id, way) REFERENCES users (id, signs_in_with) ON DELETE CASCADE;
ALTER TABLE identities ADD COLUMN way text NOT NULL GENERATED ALWAYS AS ('sso') STORED;
ALTER TABLE identities DROP CONSTRAINT identities_user_id_fkey;
ALTER TABLE identities ADD FOREIGN KEY (user_id, way) REFERENCES users (id, signs_in_with) ON DELETE CASCADE;
DROP INDEX identities_user_id;
-- risky: until now, each identity made a user of its own
CREATE UNIQUE INDEX identities_user_id ON identities (user_id);

-- A name for the session that is no secret, and the kind of device, such as "Firefox on Windows".
ALTER TABLE sessions ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE sessions ADD COLUMN device text NOT NULL DEFAULT '';
-- When this person last showed in this session who they are. Some changes need that to be recent.
ALTER TABLE sessions ADD COLUMN proven_at timestamptz NOT NULL DEFAULT 'epoch';

-- A link with which somebody who has an account confirms another address works only for that account.
ALTER TABLE email_links ADD COLUMN user_id uuid REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE email_links DROP CONSTRAINT email_links_purpose_check;
-- risky: every older link has one of the first three purposes and no user, so it fits these rules
ALTER TABLE email_links ADD CONSTRAINT email_links_purpose_check CHECK (purpose IN ('sign-up', 'administrator', 'reset', 'address'));
ALTER TABLE email_links ADD CONSTRAINT email_links_address_has_user CHECK ((purpose = 'address') = (user_id IS NOT NULL));
CREATE INDEX email_links_user_id ON email_links (user_id);

-- Somebody who went to the provider of single sign-on, and must come back in the same browser. The
-- browser only has a secret: what it is for is here, where nobody can change it.
CREATE TABLE sign_in_starts (
    -- SHA-256 of the secret in the cookie.
    token_hash   bytea PRIMARY KEY,
    purpose      text NOT NULL CHECK (purpose IN ('sign-in', 'proof')),
    -- Somebody who is signed in and shows again who they are. It is only for this session, and so
    -- only for its user.
    session_hash bytea REFERENCES sessions (token_hash) ON DELETE CASCADE,
    nonce        text NOT NULL,
    verifier     text NOT NULL,
    next         text NOT NULL,
    expires_at   timestamptz NOT NULL,
    CHECK ((purpose = 'proof') = (session_hash IS NOT NULL))
);
-- A session has one at a time, so nobody can fill this table.
CREATE UNIQUE INDEX sign_in_starts_session_hash ON sign_in_starts (session_hash);
CREATE INDEX sign_in_starts_expires_at ON sign_in_starts (expires_at);

-- A message about an account to an address that may no longer belong to it.
CREATE TABLE notices (
    id         uuid PRIMARY KEY,
    email      text NOT NULL,
    about      text NOT NULL CHECK (about IN ('address', 'password', 'deleted')),
    user_id    uuid NOT NULL, -- only to mention it: the account can be gone
    created_at timestamptz NOT NULL
);

ALTER TABLE sign_in_starts ENABLE ROW LEVEL SECURITY;
ALTER TABLE notices ENABLE ROW LEVEL SECURITY;
CREATE POLICY core ON sign_in_starts USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON notices USING (app_core()) WITH CHECK (app_core());

-- +goose Down
DROP TABLE notices, sign_in_starts;
DELETE FROM email_links WHERE purpose = 'address';
ALTER TABLE email_links DROP CONSTRAINT email_links_address_has_user, DROP CONSTRAINT email_links_purpose_check, DROP COLUMN user_id;
ALTER TABLE email_links ADD CONSTRAINT email_links_purpose_check CHECK (purpose IN ('sign-up', 'administrator', 'reset'));
ALTER TABLE sessions DROP COLUMN proven_at, DROP COLUMN device, DROP COLUMN id;
ALTER TABLE passwords DROP COLUMN way, ADD FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE identities DROP COLUMN way, ADD FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;
DROP INDEX identities_user_id;
CREATE INDEX identities_user_id ON identities (user_id);
DROP INDEX users_way;
ALTER TABLE users DROP COLUMN signs_in_with, DROP COLUMN blocked_at;
