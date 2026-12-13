BEGIN;

-- Pin all trigger lookups to the migration schema, ahead of caller-owned temporary objects.
-- 触发器只在迁移指定的模式内查找业务对象，不优先使用调用方持有的临时对象。
SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

ALTER TABLE email_challenges ADD COLUMN reauth_request bytea,
    ADD CONSTRAINT email_challenges_purpose CHECK (reauth_request IS NULL OR
        (octet_length(reauth_request) = 32 AND invitation_id IS NULL AND user_id IS NOT NULL));
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose = 'oidc_reauth' AND NOT verified_by_otp AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$') OR
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL)));

CREATE FUNCTION oidc_valid_scopes(text[]) RETURNS boolean LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT array_ndims($1) = 1 AND $1 @> ARRAY['openid'] AND $1 <@ ARRAY['openid','profile','email']
        AND cardinality($1) = (SELECT count(DISTINCT scope) FROM unnest($1) AS scope)
$$;

-- The CLI also checks parsed origins and permits loopback HTTP only outside production.
-- CLI 还会解析并检查来源，只允许非生产环境使用回环地址的 HTTP 服务。
CREATE FUNCTION oidc_valid_uris(text[]) RETURNS boolean LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT cardinality($1) <= 16 AND coalesce(array_ndims($1), 1) = 1
        AND cardinality($1) = (SELECT count(DISTINCT uri) FROM unnest($1) AS uri
            WHERE octet_length(uri) <= 2048 AND uri COLLATE "C" ~ '^https?://[^/]+(/.*)?$'
                AND uri !~ '[[:space:][:cntrl:]*?#@\\]')
$$;

CREATE TABLE oidc_clients (
    id text PRIMARY KEY CHECK (id COLLATE "C" ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,41}$' AND id !~ '[0-9]{6}'),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120 AND btrim(name) <> '' AND name !~ '[[:cntrl:]]'),
    description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500 AND description !~ '[[:cntrl:]]'),
    redirect_uris text[] NOT NULL CHECK (cardinality(redirect_uris) > 0 AND oidc_valid_uris(redirect_uris)),
    post_logout_uris text[] NOT NULL DEFAULT '{}' CHECK (oidc_valid_uris(post_logout_uris)),
    backchannel_uri text NOT NULL DEFAULT '' CHECK (backchannel_uri = '' OR oidc_valid_uris(ARRAY[backchannel_uri])),
    scopes text[] NOT NULL CHECK (oidc_valid_scopes(scopes)),
    preauthorized boolean NOT NULL DEFAULT false,
    enabled boolean NOT NULL DEFAULT true,
    secret_digest bytea CHECK (octet_length(secret_digest) = 32),
    secret_version integer NOT NULL DEFAULT 1 CHECK (secret_version > 0),
    rotated_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT oidc_clients_preauthorization CHECK (NOT preauthorized OR NOT ('email' = ANY(scopes)))
);

CREATE TABLE oidc_keys (
    kid text PRIMARY KEY CHECK (kid COLLATE "C" ~ '^[A-Za-z0-9_-]{1,42}$'),
    issuer text NOT NULL CHECK (issuer <> ''),
    public_key bytea NOT NULL CHECK (octet_length(public_key) > 0),
    private_key bytea CHECK (octet_length(private_key) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz,
    revoked_at timestamptz,
    CONSTRAINT oidc_keys_signer CHECK ((private_key IS NOT NULL) = (retired_at IS NULL AND revoked_at IS NULL))
);
CREATE UNIQUE INDEX oidc_keys_active ON oidc_keys ((true)) WHERE retired_at IS NULL AND revoked_at IS NULL;

-- A request and a provider session must refer to the very same account as the Portal session.
-- 授权请求与提供方会话必须绑定门户会话所属的同一账户。
CREATE UNIQUE INDEX sessions_oidc_owner ON sessions(id, user_id);
CREATE TABLE oidc_requests (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    browser_digest bytea NOT NULL CHECK (octet_length(browser_digest) = 32),
    client_id text NOT NULL REFERENCES oidc_clients(id),
    redirect_uri text NOT NULL CHECK (redirect_uri <> ''),
    state text NOT NULL CHECK (state <> ''),
    nonce text NOT NULL CHECK (nonce <> ''),
    challenge text NOT NULL CHECK (challenge COLLATE "C" ~ '^[A-Za-z0-9_-]{43}$'),
    scopes text[] NOT NULL CHECK (oidc_valid_scopes(scopes)),
    user_id uuid,
    session_id uuid,
    reauth boolean NOT NULL DEFAULT false,
    max_age integer CHECK (max_age BETWEEN 0 AND 999999999),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '5 minutes',
    reauthenticated_at timestamptz,
    reauth_method text,
    CONSTRAINT oidc_requests_proof CHECK (
        (reauthenticated_at IS NULL) = (reauth_method IS NULL) AND
        (reauth_method IS NULL OR (reauth AND session_id IS NOT NULL AND reauth_method IN ('passkey','email_otp')))),
    FOREIGN KEY (session_id, user_id) REFERENCES sessions(id, user_id) MATCH FULL ON DELETE CASCADE
);
CREATE INDEX oidc_requests_expiry ON oidc_requests(expires_at);
CREATE INDEX oidc_requests_session ON oidc_requests(session_id) WHERE session_id IS NOT NULL;
CREATE INDEX oidc_requests_user ON oidc_requests(user_id, client_id) WHERE user_id IS NOT NULL;
CREATE INDEX oidc_requests_client ON oidc_requests(client_id);

CREATE TABLE oidc_grants (
    user_id uuid NOT NULL REFERENCES users(id),
    client_id text NOT NULL REFERENCES oidc_clients(id),
    scopes text[] NOT NULL CHECK (oidc_valid_scopes(scopes)),
    granted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_at timestamptz,
    PRIMARY KEY (user_id, client_id)
);
CREATE INDEX oidc_grants_client ON oidc_grants(client_id) WHERE revoked_at IS NULL;

CREATE TABLE oidc_sessions (
    sid uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL,
    user_id uuid NOT NULL,
    client_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_at timestamptz,
    FOREIGN KEY (session_id, user_id) REFERENCES sessions(id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, client_id) REFERENCES oidc_grants(user_id, client_id)
);
CREATE UNIQUE INDEX oidc_sessions_active ON oidc_sessions(session_id, client_id) WHERE revoked_at IS NULL;
CREATE INDEX oidc_sessions_portal ON oidc_sessions(session_id);
CREATE INDEX oidc_sessions_grant ON oidc_sessions(user_id, client_id) WHERE revoked_at IS NULL;
CREATE INDEX oidc_sessions_revoked ON oidc_sessions(revoked_at) WHERE revoked_at IS NOT NULL;

CREATE TABLE oidc_codes (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    sid uuid NOT NULL REFERENCES oidc_sessions(sid) ON DELETE CASCADE,
    redirect_uri text NOT NULL CHECK (redirect_uri <> ''),
    challenge text NOT NULL CHECK (challenge COLLATE "C" ~ '^[A-Za-z0-9_-]{43}$'),
    nonce text NOT NULL CHECK (nonce <> ''),
    scopes text[] NOT NULL CHECK (oidc_valid_scopes(scopes)),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '60 seconds',
    used_at timestamptz,
    reauthenticated_at timestamptz,
    reauth_method text,
    CONSTRAINT oidc_codes_proof CHECK (
        (reauthenticated_at IS NULL) = (reauth_method IS NULL) AND reauth_method IN ('passkey','email_otp'))
);
CREATE INDEX oidc_codes_session ON oidc_codes(sid);
CREATE INDEX oidc_codes_expiry ON oidc_codes(expires_at);
CREATE TABLE oidc_tokens (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    code_digest bytea NOT NULL UNIQUE REFERENCES oidc_codes(digest) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '5 minutes',
    revoked_at timestamptz
);
CREATE INDEX oidc_tokens_expiry ON oidc_tokens(expires_at);

-- Confirmation and delivery may outlive either session and never keep the sessions alive.
-- 退出确认和通知投递可在会话清理后继续处理，不能反向阻止会话清理。
CREATE TABLE oidc_logouts (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    browser_digest bytea NOT NULL CHECK (octet_length(browser_digest) = 32),
    client_id text NOT NULL REFERENCES oidc_clients(id),
    session_id uuid,
    sid uuid,
    redirect_uri text NOT NULL,
    state text NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '5 minutes',
    hint_kid text
);
CREATE INDEX oidc_logouts_expiry ON oidc_logouts(expires_at);
CREATE TABLE oidc_outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    sid uuid NOT NULL UNIQUE,
    client_id text NOT NULL,
    uri text NOT NULL CHECK (uri <> ''),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    delivered_at timestamptz,
    failed_at timestamptz,
    CHECK (delivered_at IS NULL OR failed_at IS NULL)
);
CREATE INDEX oidc_outbox_ready ON oidc_outbox(next_attempt_at, id) WHERE delivered_at IS NULL AND failed_at IS NULL;

-- Keep a fixed, credential-free event shape with no foreign keys back into the revocation lock chain.
-- 事件只保留固定的非凭据字段，不通过外键反向锁定撤销链中的记录。
CREATE TABLE oidc_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    correlation_id uuid NOT NULL,
    operation text NOT NULL,
    actor_source text NOT NULL,
    actor_id uuid,
    operator text CHECK (char_length(operator) BETWEEN 1 AND 120 AND btrim(operator) <> '' AND operator !~ '[[:cntrl:]]'),
    reason text CHECK (char_length(reason) BETWEEN 1 AND 240 AND btrim(reason) <> '' AND reason !~ '[[:cntrl:]]'),
    target_user_id uuid,
    client_id text,
    kid text,
    sid uuid,
    secret_version integer,
    scopes text[],
    attempts integer,
    before_state text,
    after_state text NOT NULL,
    CONSTRAINT oidc_audit_safe_text CHECK (
        (coalesce(operator, '') || '|' || coalesce(reason, '')) COLLATE "C" !~*
        '@|[a-z0-9_-]{43}|[0-9]{6}|(cookie|authorization)\s*:|(xca_session(_dev)?|step_up_id|token|otp|password|secret|code_verifier)\s*[:=]'),
    CONSTRAINT oidc_audit_actor CHECK (
        (actor_source = 'web' AND actor_id IS NOT NULL AND operator IS NULL AND reason IS NOT NULL) OR
        (actor_source = 'cli' AND actor_id IS NULL AND operator IS NOT NULL AND reason IS NOT NULL) OR
        (actor_source = 'system' AND actor_id IS NULL AND operator IS NULL)),
    CONSTRAINT oidc_audit_target CHECK (CASE WHEN operation LIKE 'provider.%' THEN
        actor_source='cli' AND client_id IS NULL AND kid IS NULL AND secret_version IS NULL AND
        target_user_id IS NULL AND sid IS NULL AND scopes IS NULL AND attempts IS NULL
        ELSE (
        (client_id IS NULL) = (kid IS NOT NULL) AND
        (kid IS NOT NULL) = (operation LIKE 'key.%') AND
        (secret_version IS NOT NULL) = (operation LIKE 'client.%') AND
        (target_user_id IS NOT NULL) = (operation LIKE 'grant.%' OR operation LIKE 'session.%') AND
        (sid IS NOT NULL) = (operation LIKE 'session.%' OR operation LIKE 'logout.%') AND
        (scopes IS NOT NULL) = (operation LIKE 'grant.%') AND
        (attempts IS NOT NULL) = (operation LIKE 'logout.%')) END),
    CONSTRAINT oidc_audit_operation CHECK (CASE WHEN operation LIKE 'provider.%' THEN
        (operation,before_state,after_state) IN (
            ('provider.paused','active','paused'), ('provider.resumed','paused','active'),
            ('provider.decommissioned','paused','draining'), ('provider.finalized','draining','retired'),
            ('provider.finalized_with_failures','draining','retired')) AND before_state IS NOT NULL
        ELSE ((CASE operation
        WHEN 'client.created' THEN before_state IS NULL AND after_state = 'active'
        WHEN 'client.disabled' THEN before_state IN ('active','revoked') AND after_state = 'disabled'
        WHEN 'client.secret_rotated' THEN before_state IN ('active','revoked') AND after_state = 'active'
        WHEN 'client.secret_revoked' THEN before_state = 'active' AND after_state = 'revoked'
        WHEN 'key.activated' THEN before_state IS NULL AND after_state = 'active'
        WHEN 'key.retired' THEN before_state = 'active' AND after_state = 'retired'
        WHEN 'key.revoked' THEN before_state IN ('active','retired') AND after_state = 'revoked'
        WHEN 'grant.granted' THEN (before_state IS NULL OR before_state IN ('active','revoked')) AND after_state = 'active'
        WHEN 'grant.revoked' THEN before_state = 'active' AND after_state = 'revoked'
        WHEN 'session.created' THEN before_state IS NULL AND after_state = 'active'
        WHEN 'session.revoked' THEN before_state = 'active' AND after_state = 'revoked'
        WHEN 'logout.queued' THEN before_state IS NULL AND after_state = 'pending'
        WHEN 'logout.retried' THEN before_state = 'pending' AND after_state = 'pending'
        WHEN 'logout.delivered' THEN before_state = 'pending' AND after_state = 'delivered'
        WHEN 'logout.failed' THEN before_state = 'pending' AND after_state = 'failed'
        ELSE false END) IS TRUE) END)
);
CREATE INDEX oidc_audit_correlation ON oidc_audit(correlation_id, occurred_at, id);
CREATE INDEX oidc_audit_operation_time ON oidc_audit(operation, occurred_at DESC, id DESC);
CREATE INDEX oidc_audit_client_time ON oidc_audit(client_id, occurred_at DESC, id DESC) WHERE client_id IS NOT NULL;
CREATE TRIGGER oidc_audit_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON oidc_audit
    FOR EACH STATEMENT EXECUTE FUNCTION audit_reject_change();
ALTER TABLE oidc_audit ENABLE ROW LEVEL SECURITY;

CREATE FUNCTION oidc_audit_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    e oidc_audit%ROWTYPE;
BEGIN
    IF TG_OP = 'UPDATE' AND NEW IS NOT DISTINCT FROM OLD THEN
        RETURN NULL;
    END IF;
    IF TG_RELID = 'oidc_clients'::regclass THEN
        IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND ((NOT OLD.enabled AND NEW.enabled) OR
                (NEW.id, NEW.name, NEW.description, NEW.redirect_uris, NEW.post_logout_uris, NEW.backchannel_uri,
                 NEW.scopes, NEW.preauthorized, NEW.created_at) IS DISTINCT FROM
                (OLD.id, OLD.name, OLD.description, OLD.redirect_uris, OLD.post_logout_uris, OLD.backchannel_uri,
                 OLD.scopes, OLD.preauthorized, OLD.created_at))) THEN
            RAISE EXCEPTION 'client registration is immutable' USING ERRCODE = 'check_violation';
        END IF;
        e.client_id := NEW.id;
        e.secret_version := NEW.secret_version;
        IF TG_OP = 'INSERT' THEN
            IF NOT NEW.enabled OR NEW.secret_digest IS NULL THEN
                RAISE EXCEPTION 'client requires an initial credential' USING ERRCODE = 'check_violation';
            END IF;
            e.operation := 'client.created';
            e.after_state := 'active';
        ELSE
            e.before_state := CASE WHEN OLD.secret_digest IS NULL THEN 'revoked' ELSE 'active' END;
            IF OLD.enabled AND NOT NEW.enabled AND (NEW.secret_digest, NEW.secret_version, NEW.rotated_at)
                    IS NOT DISTINCT FROM (OLD.secret_digest, OLD.secret_version, OLD.rotated_at) THEN
                e.operation := 'client.disabled';
                e.after_state := 'disabled';
            ELSIF NEW.secret_digest IS NULL AND OLD.secret_digest IS NOT NULL AND
                    (NEW.enabled, NEW.secret_version, NEW.rotated_at) = (OLD.enabled, OLD.secret_version, OLD.rotated_at) THEN
                e.operation := 'client.secret_revoked';
                e.after_state := 'revoked';
            ELSIF NEW.enabled AND NEW.secret_digest IS NOT NULL AND NEW.secret_digest IS DISTINCT FROM OLD.secret_digest
                    AND NEW.secret_version = OLD.secret_version + 1 THEN
                e.operation := 'client.secret_rotated';
                e.after_state := 'active';
            ELSE
                RAISE EXCEPTION 'invalid credential transition' USING ERRCODE = 'check_violation';
            END IF;
        END IF;
    ELSIF TG_RELID = 'oidc_keys'::regclass THEN
        IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND (OLD.revoked_at IS NOT NULL OR
                (NEW.kid, NEW.issuer, NEW.public_key, NEW.created_at) IS DISTINCT FROM
                (OLD.kid, OLD.issuer, OLD.public_key, OLD.created_at) OR
                (OLD.retired_at IS NOT NULL AND NEW.retired_at IS DISTINCT FROM OLD.retired_at))) THEN
            RAISE EXCEPTION 'signing key identity and history are immutable' USING ERRCODE = 'check_violation';
        END IF;
        e.kid := NEW.kid;
        IF TG_OP = 'INSERT' THEN
            IF NEW.private_key IS NULL THEN
                RAISE EXCEPTION 'new signing key must be active' USING ERRCODE = 'check_violation';
            END IF;
            e.operation := 'key.activated';
            e.after_state := 'active';
        ELSE
            e.before_state := CASE WHEN OLD.retired_at IS NULL THEN 'active' ELSE 'retired' END;
            IF NEW.revoked_at IS NOT NULL THEN
                e.operation := 'key.revoked';
                e.after_state := 'revoked';
            ELSIF NEW.retired_at IS NOT NULL THEN
                e.operation := 'key.retired';
                e.after_state := 'retired';
            ELSE
                RAISE EXCEPTION 'replace the key under a new identifier' USING ERRCODE = 'check_violation';
            END IF;
        END IF;
    ELSIF TG_RELID = 'oidc_grants'::regclass THEN
        IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND (NEW.user_id, NEW.client_id) IS DISTINCT FROM (OLD.user_id, OLD.client_id)) THEN
            RAISE EXCEPTION 'grant identity is immutable' USING ERRCODE = 'check_violation';
        END IF;
        e.target_user_id := NEW.user_id;
        e.client_id := NEW.client_id;
        e.scopes := NEW.scopes;
        IF TG_OP = 'UPDATE' THEN
            e.before_state := CASE WHEN OLD.revoked_at IS NULL THEN 'active' ELSE 'revoked' END;
        END IF;
        IF NEW.revoked_at IS NULL THEN
            IF NOT EXISTS (SELECT FROM oidc_clients WHERE id = NEW.client_id AND enabled
                    AND secret_digest IS NOT NULL AND NEW.scopes <@ scopes) OR
               NOT EXISTS (SELECT FROM users WHERE id = NEW.user_id AND status = 'active') THEN
                RAISE EXCEPTION 'grant not permitted' USING ERRCODE = 'check_violation';
            END IF;
            e.operation := 'grant.granted';
            e.after_state := 'active';
        ELSE
            IF (NEW.scopes, NEW.granted_at) IS DISTINCT FROM (OLD.scopes, OLD.granted_at) THEN
                RAISE EXCEPTION 'revocation cannot rewrite consent' USING ERRCODE = 'check_violation';
            END IF;
            e.operation := 'grant.revoked';
            e.after_state := 'revoked';
        END IF;
    ELSIF TG_RELID = 'oidc_sessions'::regclass THEN
        IF TG_OP = 'INSERT' THEN
            IF NEW.revoked_at IS NOT NULL OR NOT EXISTS (SELECT FROM oidc_grants
                    WHERE user_id = NEW.user_id AND client_id = NEW.client_id AND revoked_at IS NULL) THEN
                RAISE EXCEPTION 'provider session requires an active grant' USING ERRCODE = 'check_violation';
            END IF;
            e.operation := 'session.created';
            e.after_state := 'active';
            e.sid := NEW.sid;
            e.client_id := NEW.client_id;
            e.target_user_id := NEW.user_id;
        ELSE
            IF TG_OP = 'DELETE' AND OLD.revoked_at IS NOT NULL THEN
                RETURN NULL;
            END IF;
            IF TG_OP = 'UPDATE' AND (OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL OR
                    (NEW.sid, NEW.session_id, NEW.user_id, NEW.client_id, NEW.created_at) IS DISTINCT FROM
                    (OLD.sid, OLD.session_id, OLD.user_id, OLD.client_id, OLD.created_at)) THEN
                RAISE EXCEPTION 'provider session cannot be rebound or reopened' USING ERRCODE = 'check_violation';
            END IF;
            e.operation := 'session.revoked';
            e.before_state := 'active';
            e.after_state := 'revoked';
            e.sid := OLD.sid;
            e.client_id := OLD.client_id;
            e.target_user_id := OLD.user_id;
        END IF;
    ELSIF TG_RELID = 'oidc_outbox'::regclass THEN
        IF TG_OP = 'DELETE' THEN
            IF OLD.delivered_at IS NULL AND OLD.failed_at IS NULL THEN
                RAISE EXCEPTION 'pending logout delivery cannot be removed' USING ERRCODE = 'check_violation';
            END IF;
            RETURN NULL;
        END IF;
        e.client_id := NEW.client_id;
        e.sid := NEW.sid;
        e.attempts := NEW.attempts;
        IF TG_OP = 'INSERT' THEN
            e.operation := 'logout.queued';
            e.after_state := 'pending';
        ELSE
            IF OLD.delivered_at IS NOT NULL OR OLD.failed_at IS NOT NULL OR NEW.attempts < OLD.attempts OR
                    (NEW.id, NEW.sid, NEW.client_id, NEW.uri, NEW.created_at) IS DISTINCT FROM
                    (OLD.id, OLD.sid, OLD.client_id, OLD.uri, OLD.created_at) THEN
                RAISE EXCEPTION 'logout destination and terminal result are immutable' USING ERRCODE = 'check_violation';
            END IF;
            e.before_state := 'pending';
            IF NEW.delivered_at IS NOT NULL THEN
                e.operation := 'logout.delivered';
                e.after_state := 'delivered';
            ELSIF NEW.failed_at IS NOT NULL THEN
                e.operation := 'logout.failed';
                e.after_state := 'failed';
            ELSIF NEW.attempts <> OLD.attempts THEN
                e.operation := 'logout.retried';
                e.after_state := 'pending';
            ELSE
                RETURN NULL;
            END IF;
        END IF;
    ELSE
        RAISE EXCEPTION 'invalid OIDC audit source' USING ERRCODE = 'check_violation';
    END IF;
    e.correlation_id := nullif(current_setting('xca.correlation_id', true), '')::uuid;
    IF e.correlation_id IS NULL THEN
        e.correlation_id := gen_random_uuid();
        PERFORM set_config('xca.correlation_id', e.correlation_id::text, true);
    END IF;
    e.actor_id := nullif(current_setting('xca.actor_id', true), '')::uuid;
    e.operator := nullif(current_setting('xca.operator', true), '');
    e.reason := nullif(current_setting('xca.reason', true), '');
    e.actor_source := CASE WHEN e.actor_id IS NOT NULL THEN 'web' WHEN e.operator IS NOT NULL THEN 'cli' ELSE 'system' END;
    INSERT INTO oidc_audit (correlation_id, operation, actor_source, actor_id, operator, reason, target_user_id,
        client_id, kid, sid, secret_version, scopes, attempts, before_state, after_state)
    VALUES (e.correlation_id, e.operation, e.actor_source, e.actor_id, e.operator, e.reason, e.target_user_id,
        e.client_id, e.kid, e.sid, e.secret_version, e.scopes, e.attempts, e.before_state, e.after_state);
    IF e.operation = 'session.revoked' THEN
        INSERT INTO oidc_outbox (sid, client_id, uri)
            SELECT e.sid, id, backchannel_uri FROM oidc_clients WHERE id = e.client_id AND backchannel_uri <> '';
    END IF;
    RETURN NULL;
END;
$$;
CREATE TRIGGER oidc_audit_client AFTER INSERT OR UPDATE OR DELETE ON oidc_clients
    FOR EACH ROW EXECUTE FUNCTION oidc_audit_change();
CREATE TRIGGER oidc_audit_key AFTER INSERT OR UPDATE OR DELETE ON oidc_keys
    FOR EACH ROW EXECUTE FUNCTION oidc_audit_change();
CREATE TRIGGER oidc_audit_grant AFTER INSERT OR UPDATE OR DELETE ON oidc_grants
    FOR EACH ROW EXECUTE FUNCTION oidc_audit_change();
CREATE TRIGGER oidc_audit_session AFTER INSERT OR UPDATE OR DELETE ON oidc_sessions
    FOR EACH ROW EXECUTE FUNCTION oidc_audit_change();
CREATE TRIGGER oidc_audit_logout AFTER INSERT OR UPDATE OR DELETE ON oidc_outbox
    FOR EACH ROW EXECUTE FUNCTION oidc_audit_change();

CREATE FUNCTION oidc_revoke() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_RELID = 'users'::regclass THEN
        -- Re-enabling an account must never restore a prior browser session, even outside the CLI.
        -- 账户恢复不能让旧浏览器会话重新生效，包括通过运维命令之外的途径停用的账户。
        WITH active AS (
            SELECT id FROM sessions WHERE user_id = NEW.id AND revoked_at IS NULL ORDER BY id FOR UPDATE
        )
        UPDATE sessions s SET revoked_at = clock_timestamp() FROM active WHERE s.id = active.id;
        UPDATE oidc_grants SET revoked_at = clock_timestamp() WHERE user_id = NEW.id AND revoked_at IS NULL;
        DELETE FROM oidc_requests WHERE user_id = NEW.id;
    ELSIF TG_RELID = 'oidc_clients'::regclass THEN
        UPDATE oidc_grants SET revoked_at = clock_timestamp() WHERE client_id = NEW.id AND revoked_at IS NULL;
        DELETE FROM oidc_requests WHERE client_id = NEW.id;
        DELETE FROM oidc_logouts WHERE client_id = NEW.id;
    ELSIF TG_RELID = 'oidc_grants'::regclass THEN
        DELETE FROM oidc_requests WHERE user_id = NEW.user_id AND client_id = NEW.client_id;
        UPDATE oidc_sessions SET revoked_at = NEW.revoked_at
            WHERE user_id = NEW.user_id AND client_id = NEW.client_id AND revoked_at IS NULL;
    ELSIF TG_RELID = 'sessions'::regclass THEN
        DELETE FROM oidc_requests WHERE session_id = NEW.id;
        UPDATE oidc_sessions SET revoked_at = NEW.revoked_at WHERE session_id = NEW.id AND revoked_at IS NULL;
    ELSE
        RAISE EXCEPTION 'invalid OIDC revocation source' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;
CREATE TRIGGER oidc_revoke_account AFTER UPDATE OF status ON users
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status AND NEW.status = 'disabled') EXECUTE FUNCTION oidc_revoke();
CREATE TRIGGER oidc_revoke_client AFTER UPDATE OF enabled, secret_digest ON oidc_clients
    FOR EACH ROW WHEN ((OLD.enabled AND NOT NEW.enabled) OR (OLD.secret_digest IS NOT NULL AND NEW.secret_digest IS NULL))
    EXECUTE FUNCTION oidc_revoke();
CREATE TRIGGER oidc_revoke_grant AFTER UPDATE OF revoked_at ON oidc_grants
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION oidc_revoke();
CREATE TRIGGER oidc_revoke_session AFTER UPDATE OF revoked_at ON sessions
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION oidc_revoke();

CREATE TABLE oidc_provider (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    state text NOT NULL CHECK (state IN ('active','paused','draining','retired'))
);
INSERT INTO oidc_provider(state) VALUES ('active');

-- The row lock excludes concurrent code issuance and exchanges across API instances.
-- 单行锁使所有 API 实例的授权码签发和兑换与状态变更互斥。
CREATE FUNCTION oidc_provider_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    event text;
BEGIN
    PERFORM set_config('xca.correlation_id',gen_random_uuid()::text,true);
    IF NEW.state='paused' AND OLD.state='active' THEN
        event := 'provider.paused';
        DELETE FROM oidc_requests;
        DELETE FROM oidc_logouts;
        UPDATE oidc_sessions SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
    ELSIF NEW.state='active' AND OLD.state='paused' THEN
        event := 'provider.resumed';
    ELSIF NEW.state='draining' AND OLD.state='paused' THEN
        event := 'provider.decommissioned';
        UPDATE oidc_clients SET enabled=false WHERE enabled;
        UPDATE oidc_grants SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
    ELSIF NEW.state='retired' AND OLD.state='draining' THEN
        IF EXISTS (SELECT FROM oidc_outbox WHERE delivered_at IS NULL AND failed_at IS NULL)
            OR EXISTS (SELECT FROM oidc_sessions WHERE revoked_at IS NULL)
            OR EXISTS (SELECT FROM oidc_grants WHERE revoked_at IS NULL)
            OR EXISTS (SELECT FROM oidc_clients WHERE enabled) THEN
            RAISE EXCEPTION 'provider still draining' USING ERRCODE='check_violation';
        END IF;
        IF EXISTS (SELECT FROM oidc_outbox WHERE failed_at IS NOT NULL) THEN
            IF current_setting('xca.accept_failures',true) IS DISTINCT FROM 'true' THEN
                RAISE EXCEPTION 'unacknowledged failures' USING ERRCODE='check_violation';
            END IF;
            event := 'provider.finalized_with_failures';
        ELSE
            event := 'provider.finalized';
        END IF;
    ELSE
        RAISE EXCEPTION 'invalid provider transition' USING ERRCODE='check_violation';
    END IF;
    INSERT INTO oidc_audit(correlation_id,operation,actor_source,operator,reason,before_state,after_state)
        VALUES (current_setting('xca.correlation_id')::uuid,event,'cli',current_setting('xca.operator'),
            current_setting('xca.reason'),OLD.state,NEW.state);
    RETURN NULL;
END;
$$;
CREATE TRIGGER oidc_provider_transition AFTER UPDATE ON oidc_provider
    FOR EACH ROW EXECUTE FUNCTION oidc_provider_change();

-- Row locks need UPDATE on one column; the immutable identifiers do not permit administration.
-- 行锁需要至少一列的更新权限，只授予不可变标识列的权限，不授予管理权限。
REVOKE ALL ON oidc_audit, oidc_clients, oidc_keys, oidc_outbox, oidc_provider FROM PUBLIC;
REVOKE ALL ON FUNCTION oidc_audit_change(), oidc_revoke(), oidc_provider_change() FROM PUBLIC;
DO $$
DECLARE
    grantee record;
BEGIN
    FOR grantee IN SELECT c.relname, r.rolname, bool_or(a.privilege_type = 'UPDATE') AS can_lock
        FROM pg_class c, LATERAL aclexplode(c.relacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE c.oid IN ('oidc_audit'::regclass, 'oidc_clients'::regclass, 'oidc_keys'::regclass, 'oidc_outbox'::regclass, 'oidc_provider'::regclass)
            AND a.grantee <> c.relowner GROUP BY c.relname, r.rolname
    LOOP
        IF grantee.relname = 'oidc_audit' THEN
            EXECUTE format('REVOKE ALL ON oidc_audit FROM %I', grantee.rolname);
        ELSIF grantee.relname = 'oidc_outbox' THEN
            EXECUTE format('REVOKE INSERT, TRUNCATE, REFERENCES, TRIGGER ON oidc_outbox FROM %I', grantee.rolname);
        ELSE
            EXECUTE format('REVOKE INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER ON %I FROM %I',
                grantee.relname, grantee.rolname);
            IF grantee.can_lock THEN
                EXECUTE format('GRANT UPDATE (%I) ON %I TO %I', CASE grantee.relname
                    WHEN 'oidc_keys' THEN 'kid' WHEN 'oidc_provider' THEN 'singleton' ELSE 'id' END,
                    grantee.relname, grantee.rolname);
            END IF;
        END IF;
    END LOOP;
    FOR grantee IN SELECT f.proname, r.rolname
        FROM pg_proc f, LATERAL aclexplode(f.proacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE f.oid IN ('oidc_audit_change()'::regprocedure, 'oidc_revoke()'::regprocedure, 'oidc_provider_change()'::regprocedure)
            AND a.grantee <> f.proowner
    LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %I() FROM %I', grantee.proname, grantee.rolname);
    END LOOP;
END;
$$;

COMMIT;
