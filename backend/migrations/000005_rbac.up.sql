BEGIN;

CREATE TABLE roles (
    id text PRIMARY KEY,
    requires_active_member boolean NOT NULL,
    web_delegable boolean NOT NULL,
    CHECK ((id = 'access_admin' AND NOT requires_active_member AND NOT web_delegable) OR
           (id = 'membership_admin' AND requires_active_member AND web_delegable))
);
INSERT INTO roles VALUES ('access_admin', false, false), ('membership_admin', true, true);

CREATE TABLE permissions (
    id text PRIMARY KEY CHECK (id IN ('membership.read', 'membership.status.manage',
        'department.assignment.manage', 'rbac.catalog.read', 'rbac.assignment.read',
        'rbac.assignment.grant', 'rbac.assignment.revoke'))
);
INSERT INTO permissions VALUES ('membership.read'), ('membership.status.manage'),
    ('department.assignment.manage'), ('rbac.catalog.read'), ('rbac.assignment.read'),
    ('rbac.assignment.grant'), ('rbac.assignment.revoke');

CREATE TABLE role_permissions (
    role_id text NOT NULL REFERENCES roles(id),
    permission_id text NOT NULL REFERENCES permissions(id),
    PRIMARY KEY (role_id, permission_id),
    CHECK ((role_id = 'membership_admin' AND permission_id IN
            ('membership.read', 'membership.status.manage', 'department.assignment.manage')) OR
           (role_id = 'access_admin' AND permission_id IN
            ('rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke')))
);
INSERT INTO role_permissions SELECT CASE WHEN id LIKE 'rbac.%' THEN 'access_admin' ELSE 'membership_admin' END, id
    FROM permissions;

CREATE TABLE role_assignments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id),
    role_id text NOT NULL REFERENCES roles(id),
    scope text NOT NULL CHECK (scope = 'global'),
    granted_by uuid REFERENCES users(id),
    grant_operator text CHECK (char_length(btrim(grant_operator)) BETWEEN 1 AND 120),
    grant_source text NOT NULL CHECK (grant_source IN ('web', 'cli_bootstrap', 'cli_recover', 'cli')),
    grant_reason text NOT NULL CHECK (char_length(btrim(grant_reason)) BETWEEN 1 AND 240),
    granted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_by uuid REFERENCES users(id),
    revoke_operator text CHECK (char_length(btrim(revoke_operator)) BETWEEN 1 AND 120),
    revoke_source text CHECK (revoke_source IN ('web', 'cli', 'membership_lifecycle', 'account_lifecycle')),
    revoke_reason text CHECK (char_length(btrim(revoke_reason)) BETWEEN 1 AND 240),
    revoked_at timestamptz CHECK (revoked_at >= granted_at),
    CHECK ((grant_source = 'web') = (granted_by IS NOT NULL)),
    CHECK ((grant_source <> 'web') = (grant_operator IS NOT NULL)),
    CHECK (COALESCE(revoke_source IN ('cli', 'account_lifecycle'), false) = (revoke_operator IS NOT NULL)),
    CHECK (grant_source <> 'web' OR (role_id = 'membership_admin' AND granted_by <> user_id)),
    CHECK ((revoked_at IS NULL AND revoke_source IS NULL AND revoke_reason IS NULL AND revoked_by IS NULL) OR
           (revoked_at IS NOT NULL AND revoke_source IS NOT NULL AND revoke_reason IS NOT NULL AND
            ((revoke_source = 'web') = (revoked_by IS NOT NULL)))),
    CHECK (revoke_source IS DISTINCT FROM 'web' OR (role_id = 'membership_admin' AND revoked_by <> user_id))
);
CREATE UNIQUE INDEX role_assignments_current ON role_assignments (user_id, role_id, scope) WHERE revoked_at IS NULL;
CREATE INDEX role_assignments_directory ON role_assignments (granted_at DESC, id DESC);
CREATE INDEX role_assignments_access_admin ON role_assignments (user_id) WHERE role_id = 'access_admin' AND revoked_at IS NULL;

CREATE FUNCTION rbac_preserve_assignment_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'role assignment history cannot be deleted' USING ERRCODE = 'check_violation';
END;
$$;
CREATE TRIGGER rbac_preserve_assignment_history BEFORE DELETE ON role_assignments
    FOR EACH ROW EXECUTE FUNCTION rbac_preserve_assignment_history();

CREATE FUNCTION rbac_end_membership_assignments() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.status IN ('suspended', 'left') AND NEW.status IS DISTINCT FROM OLD.status THEN
        UPDATE role_assignments SET revoked_at = clock_timestamp(),
            revoke_source = 'membership_lifecycle', revoke_reason = 'membership ' || NEW.status
        WHERE user_id = NEW.user_id AND role_id = 'membership_admin' AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER rbac_end_membership_assignments AFTER UPDATE OF status ON memberships
    FOR EACH ROW EXECUTE FUNCTION rbac_end_membership_assignments();

ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_purpose_check;
ALTER TABLE passkey_step_up ADD COLUMN operation_target text;
ALTER TABLE passkey_step_up ADD COLUMN verified_by_otp boolean NOT NULL DEFAULT false;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke') AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$' AND
        (NOT verified_by_otp OR credential_id IS NULL))
);

COMMIT;
