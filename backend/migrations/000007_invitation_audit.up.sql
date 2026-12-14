BEGIN;

-- Keep security-definer lookups in the migration schema even when the caller owns temporary tables.
-- 即使调用方持有临时表，也只在迁移指定的模式内查找业务对象。
SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

ALTER TABLE permissions DROP CONSTRAINT permissions_id_check;
ALTER TABLE permissions ADD CONSTRAINT permissions_id_check CHECK (id IN (
    'membership.read', 'membership.status.manage', 'department.assignment.manage', 'audit.membership.read',
    'invitation.read', 'invitation.create', 'invitation.revoke',
    'rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read'));
ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_check CHECK (
    (role_id = 'membership_admin' AND permission_id IN ('membership.read', 'membership.status.manage',
        'department.assignment.manage', 'audit.membership.read', 'invitation.read', 'invitation.create', 'invitation.revoke')) OR
    (role_id = 'access_admin' AND permission_id IN ('rbac.catalog.read', 'rbac.assignment.read',
        'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read')));
INSERT INTO permissions VALUES ('invitation.read'), ('invitation.create'), ('invitation.revoke');
INSERT INTO role_permissions VALUES ('membership_admin', 'invitation.read'), ('membership_admin', 'invitation.create'),
    ('membership_admin', 'invitation.revoke');

ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL)));

ALTER TABLE invitations ADD COLUMN request_id uuid UNIQUE;
CREATE INDEX invitations_created ON invitations(created_at DESC, id DESC);

ALTER TABLE audit_events
    ADD COLUMN invitation_id uuid REFERENCES invitations(id),
    ALTER COLUMN target_user_id DROP NOT NULL,
    DROP CONSTRAINT audit_events_actor_check,
    DROP CONSTRAINT audit_events_target_check,
    DROP CONSTRAINT audit_events_operation_check;
CREATE UNIQUE INDEX audit_events_invitation_operation ON audit_events(invitation_id, operation) WHERE invitation_id IS NOT NULL;

-- Apply the privacy rule to new events without inspecting or rewriting immutable history.
-- 只对新增事件执行隐私检查，不读取或改写既有审计记录。
ALTER TABLE audit_events ADD CONSTRAINT audit_events_safe_text CHECK (
    (coalesce(operator, '') || '|' || coalesce(reason, '')) COLLATE "C" !~*
    '@|[a-z0-9_-]{43}|[0-9]{6}|(cookie|authorization)\s*:|(xca_session(_dev)?|step_up_id|token|otp|password)\s*[:=]'
) NOT VALID;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_actor_check CHECK (
    (actor_source = 'web' AND actor_id IS NOT NULL AND operator IS NULL AND
        (reason IS NULL) = (operation = 'invitation.used')) OR
    (actor_source = 'cli' AND actor_id IS NULL AND operator IS NOT NULL AND reason IS NOT NULL) OR
    (actor_source = 'system' AND actor_id IS NULL AND operator IS NULL));
ALTER TABLE audit_events ADD CONSTRAINT audit_events_target_check CHECK (
    ((domain = 'membership' AND target_type IN ('membership', 'department_assignment', 'invitation')) OR
     (domain = 'rbac' AND target_type IN ('role_assignment', 'account'))) AND
    (target_type = 'invitation') = (invitation_id IS NOT NULL) AND
    (target_user_id IS NULL) = (operation IN ('invitation.created', 'invitation.revoked')) AND
    (target_type = 'department_assignment') = (department_assignment_id IS NOT NULL) AND
    (target_type = 'department_assignment') = (department_slug IS NOT NULL) AND
    (target_type = 'role_assignment') = (role_assignment_id IS NOT NULL) AND
    (target_type = 'role_assignment') = (role_id IS NOT NULL));
ALTER TABLE audit_events ADD CONSTRAINT audit_events_operation_check CHECK ((CASE target_type
    WHEN 'invitation' THEN
        (operation = 'invitation.created' AND before_state IS NULL AND after_state = 'active') OR
        (operation = 'invitation.revoked' AND before_state = 'active' AND after_state = 'revoked') OR
        (operation = 'invitation.used' AND before_state = 'active' AND after_state = 'used'
            AND actor_source = 'web' AND actor_id = target_user_id)
    WHEN 'membership' THEN after_state IN ('pending', 'active', 'suspended', 'left') AND
        ((operation = 'membership.created' AND before_state IS NULL) OR
         (operation = 'membership.status_changed' AND before_state IN ('pending', 'active', 'suspended', 'left')
            AND before_state <> after_state))
    WHEN 'department_assignment' THEN
        (operation = 'department.assigned' AND before_state IS NULL AND after_state = 'assigned') OR
        (operation = 'department.ended' AND before_state = 'assigned' AND after_state = 'ended')
    WHEN 'role_assignment' THEN role_id IN ('membership_admin', 'access_admin') AND reason IS NOT NULL AND (
        (operation = 'role.granted' AND actor_source IN ('web', 'cli') AND before_state IS NULL AND after_state = 'granted') OR
        (operation IN ('role.bootstrap', 'role.recover') AND role_id = 'access_admin' AND actor_source = 'cli'
            AND before_state IS NULL AND after_state = 'granted') OR
        (operation = 'role.revoked' AND before_state = 'granted' AND after_state = 'revoked'))
    WHEN 'account' THEN operation = 'account.disabled' AND before_state = 'active' AND after_state = 'disabled'
    ELSE false END) IS TRUE);

CREATE FUNCTION audit_invitation_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    e audit_events%ROWTYPE;
BEGIN
    IF TG_RELID <> 'invitations'::regclass THEN
        RAISE EXCEPTION 'invalid invitation audit source' USING ERRCODE = 'check_violation';
    END IF;
    IF TG_OP = 'UPDATE' AND (OLD.used_at IS NOT NULL OR OLD.revoked_at IS NOT NULL OR
            NEW.request_id IS DISTINCT FROM OLD.request_id) THEN
        RAISE EXCEPTION 'invitation history cannot be rewritten' USING ERRCODE = 'check_violation';
    END IF;
    e.correlation_id := nullif(current_setting('xca.correlation_id', true), '')::uuid;
    IF e.correlation_id IS NULL THEN
        e.correlation_id := gen_random_uuid();
        PERFORM set_config('xca.correlation_id', e.correlation_id::text, true);
    END IF;
    IF TG_OP = 'INSERT' OR NEW.revoked_at IS NOT NULL THEN
        e.actor_id := nullif(current_setting('xca.actor_id', true), '')::uuid;
        e.operator := nullif(current_setting('xca.operator', true), '');
        e.reason := nullif(current_setting('xca.reason', true), '');
        e.actor_source := CASE WHEN e.actor_id IS NOT NULL THEN 'web' WHEN e.operator IS NOT NULL THEN 'cli' ELSE 'system' END;
    END IF;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO audit_events (domain, operation, actor_source, actor_id, operator, reason, target_type,
            invitation_id, after_state, correlation_id)
        VALUES ('membership', 'invitation.created', e.actor_source, e.actor_id, e.operator, e.reason, 'invitation',
            NEW.id, 'active', e.correlation_id);
    END IF;
    IF NEW.used_at IS NOT NULL THEN
        INSERT INTO audit_events (domain, operation, actor_source, actor_id, target_type, target_user_id,
            invitation_id, before_state, after_state, correlation_id)
        VALUES ('membership', 'invitation.used', 'web', NEW.user_id, 'invitation', NEW.user_id,
            NEW.id, 'active', 'used', e.correlation_id);
    ELSIF NEW.revoked_at IS NOT NULL THEN
        INSERT INTO audit_events (domain, operation, actor_source, actor_id, operator, reason, target_type,
            invitation_id, before_state, after_state, correlation_id)
        VALUES ('membership', 'invitation.revoked', e.actor_source, e.actor_id, e.operator, e.reason, 'invitation',
            NEW.id, 'active', 'revoked', e.correlation_id);
    END IF;
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION audit_invitation_change() FROM PUBLIC;
CREATE TRIGGER audit_invitation_insert AFTER INSERT ON invitations
    FOR EACH ROW EXECUTE FUNCTION audit_invitation_change();
CREATE TRIGGER audit_invitation_transition AFTER UPDATE OF used_at, revoked_at, user_id, request_id ON invitations
    FOR EACH ROW WHEN ((OLD.used_at, OLD.revoked_at, OLD.user_id, OLD.request_id) IS DISTINCT FROM
        (NEW.used_at, NEW.revoked_at, NEW.user_id, NEW.request_id)) EXECUTE FUNCTION audit_invitation_change();

COMMIT;
