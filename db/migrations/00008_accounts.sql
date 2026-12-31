-- +goose Up
-- Managing an account, by the person itself and by an administrator.

-- Somebody who is blocked cannot do anything. The time is in the table of users, because everything
-- that a person does for themselves first locks that record: see internal/core/users/access.go.
ALTER TABLE users ADD COLUMN blocked_at timestamptz;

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

-- An account of single sign-on that somebody wants to connect. It waits here until they looked at it
-- and said yes, in the same session.
CREATE TABLE waiting_identities (
    session_hash   bytea PRIMARY KEY REFERENCES sessions (token_hash) ON DELETE CASCADE,
    issuer         text NOT NULL,
    subject        text NOT NULL,
    email          text,
    email_verified boolean,
    is_admin       boolean NOT NULL,
    -- As the provider wrote it, to show.
    shown_as       text NOT NULL,
    expires_at     timestamptz NOT NULL
);

-- A message about an account to an address that may no longer belong to it.
CREATE TABLE notices (
    id         uuid PRIMARY KEY,
    email      text NOT NULL,
    about      text NOT NULL CHECK (about IN ('address', 'sign-in', 'deleted')),
    user_id    uuid NOT NULL, -- only to mention it: the account can be gone
    created_at timestamptz NOT NULL
);

ALTER TABLE waiting_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE notices ENABLE ROW LEVEL SECURITY;
CREATE POLICY core ON waiting_identities USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON notices USING (app_core()) WITH CHECK (app_core());

-- +goose Down
DROP TABLE notices, waiting_identities;
DELETE FROM email_links WHERE purpose = 'address';
ALTER TABLE email_links DROP CONSTRAINT email_links_address_has_user, DROP CONSTRAINT email_links_purpose_check, DROP COLUMN user_id;
ALTER TABLE email_links ADD CONSTRAINT email_links_purpose_check CHECK (purpose IN ('sign-up', 'administrator', 'reset'));
ALTER TABLE sessions DROP COLUMN proven_at, DROP COLUMN device, DROP COLUMN id;
ALTER TABLE users DROP COLUMN blocked_at;
