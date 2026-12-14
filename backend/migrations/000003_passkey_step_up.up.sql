BEGIN;

CREATE TABLE passkey_step_up (
    flow_id bytea PRIMARY KEY CHECK (octet_length(flow_id) = 32),
    user_id uuid NOT NULL REFERENCES users(id),
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    purpose text NOT NULL CHECK (purpose IN ('register', 'revoke')),
    rp_id text NOT NULL CHECK (char_length(rp_id) BETWEEN 1 AND 253),
    origin text NOT NULL CHECK (origin <> ''),
    session_data jsonb NOT NULL CHECK (jsonb_typeof(session_data) = 'object'),
    credential_id uuid REFERENCES passkey_credentials(id),
    expires_at timestamptz NOT NULL,
    UNIQUE (session_id, purpose)
);
CREATE INDEX passkey_step_up_expiry ON passkey_step_up (expires_at);

COMMIT;
