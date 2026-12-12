BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);
DROP TRIGGER audit_invitation_transition ON invitations;
DROP TRIGGER audit_invitation_insert ON invitations;
DROP FUNCTION audit_invitation_change();

-- Restore from backup to recover invitation events, request IDs and proofs after this downgrade.
-- 回退后如需恢复邀请事件、请求标识和二次认证证明，必须使用备份。
LOCK TABLE audit_events IN ACCESS EXCLUSIVE MODE;
ALTER TABLE audit_events DISABLE TRIGGER audit_events_immutable;
DELETE FROM audit_events WHERE target_type = 'invitation' AND invitation_id IS NOT NULL;
ALTER TABLE audit_events ENABLE TRIGGER audit_events_immutable;
ALTER TABLE audit_events
    DROP CONSTRAINT audit_events_safe_text,
    DROP CONSTRAINT audit_events_actor_check,
    DROP CONSTRAINT audit_events_target_check,
    DROP CONSTRAINT audit_events_operation_check,
    ALTER COLUMN target_user_id SET NOT NULL,
    DROP COLUMN invitation_id;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_actor_check CHECK (
    (actor_source = 'web' AND actor_id IS NOT NULL AND operator IS NULL AND reason IS NOT NULL) OR
    (actor_source = 'cli' AND actor_id IS NULL AND operator IS NOT NULL AND reason IS NOT NULL) OR
    (actor_source = 'system' AND actor_id IS NULL AND operator IS NULL));
ALTER TABLE audit_events ADD CONSTRAINT audit_events_target_check CHECK (
    ((domain = 'membership' AND target_type IN ('membership', 'department_assignment')) OR
     (domain = 'rbac' AND target_type IN ('role_assignment', 'account'))) AND
    (target_type = 'department_assignment') = (department_assignment_id IS NOT NULL) AND
    (target_type = 'department_assignment') = (department_slug IS NOT NULL) AND
    (target_type = 'role_assignment') = (role_assignment_id IS NOT NULL) AND
    (target_type = 'role_assignment') = (role_id IS NOT NULL));
ALTER TABLE audit_events ADD CONSTRAINT audit_events_operation_check CHECK ((CASE target_type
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

DROP INDEX invitations_created;
ALTER TABLE invitations DROP COLUMN request_id;
DELETE FROM passkey_step_up WHERE purpose IN ('invitation_create', 'invitation_revoke');
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status') AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$' AND (NOT verified_by_otp OR credential_id IS NULL)));

DELETE FROM role_permissions WHERE permission_id IN ('invitation.read', 'invitation.create', 'invitation.revoke');
DELETE FROM permissions WHERE id IN ('invitation.read', 'invitation.create', 'invitation.revoke');
ALTER TABLE permissions DROP CONSTRAINT permissions_id_check;
ALTER TABLE permissions ADD CONSTRAINT permissions_id_check CHECK (id IN (
    'membership.read', 'membership.status.manage', 'department.assignment.manage', 'audit.membership.read',
    'rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read'));
ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_check CHECK (
    (role_id = 'membership_admin' AND permission_id IN ('membership.read', 'membership.status.manage',
        'department.assignment.manage', 'audit.membership.read')) OR
    (role_id = 'access_admin' AND permission_id IN ('rbac.catalog.read', 'rbac.assignment.read',
        'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read')));

COMMIT;
