-- Long-lived account credentials. Only the SHA-256 of the raw key is stored;
-- deleting an account removes its keys.
CREATE TABLE IF NOT EXISTS account_access_keys (
    id           text        PRIMARY KEY,
    account_id   text        NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    name         text        NOT NULL,
    prefix       text        NOT NULL,
    token_hash   text        NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz,
    last_used_at timestamptz
);

CREATE INDEX IF NOT EXISTS account_access_keys_account_idx
    ON account_access_keys (account_id, created_at DESC, id DESC);
