BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Restore from backup to recover activity, Pulse, and activity_admin history after rollback.
-- 回退后如需恢复活动、签到及活动管理员历史，必须使用备份。
DROP TRIGGER IF EXISTS activity_revoke_tokens_on_role_revoke ON role_assignments;
DROP FUNCTION IF EXISTS activity_revoke_tokens_on_role_revoke();
DROP TRIGGER activity_end_account_organizers ON users;
DROP FUNCTION activity_end_account_organizers();

CREATE OR REPLACE FUNCTION rbac_end_membership_assignments() RETURNS trigger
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

DROP TABLE activity_audit_events, activity_exports, activity_projection_tokens,
    activity_attendance, activity_checkin_challenges, activity_checkin_sessions,
    activity_checkpoints, activity_registrations, activity_organizers, activities;
DROP SEQUENCE activity_registration_waitlist_seq;
DROP FUNCTION IF EXISTS activity_projection_tokens_preserve_history(),
    activity_revoke_tokens_on_lifecycle(), activity_revoke_tokens_on_organizer_revoke();
DROP FUNCTION activity_audit_record_change(),
    activity_attendance_preserve_history(), activity_organizer_preserve_history(),
    activities_preserve_records(), activities_enforce_lifecycle();

DELETE FROM passkey_step_up WHERE purpose IN (
    'activity_checkin', 'activity_cancel', 'activity_archive', 'activity_organizer', 'activity_attendance_override'
);
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose = 'oidc_reauth' AND NOT verified_by_otp AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$') OR
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL))
);

LOCK TABLE audit_events IN ACCESS EXCLUSIVE MODE;
ALTER TABLE audit_events DISABLE TRIGGER audit_events_immutable;
DELETE FROM audit_events WHERE role_id = 'activity_admin';
ALTER TABLE audit_events ENABLE TRIGGER audit_events_immutable;

ALTER TABLE audit_events DROP CONSTRAINT audit_events_operation_check;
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

LOCK TABLE role_assignments IN ACCESS EXCLUSIVE MODE;
ALTER TABLE role_assignments DISABLE TRIGGER rbac_preserve_assignment_history;
DELETE FROM role_assignments WHERE role_id = 'activity_admin';
ALTER TABLE role_assignments ENABLE TRIGGER rbac_preserve_assignment_history;

ALTER TABLE role_assignments DROP CONSTRAINT role_assignments_web_grant_check;
ALTER TABLE role_assignments DROP CONSTRAINT role_assignments_web_revoke_check;
ALTER TABLE role_assignments ADD CHECK (grant_source <> 'web' OR (role_id = 'membership_admin' AND granted_by <> user_id));
ALTER TABLE role_assignments ADD CHECK (revoke_source IS DISTINCT FROM 'web' OR (role_id = 'membership_admin' AND revoked_by <> user_id));

DELETE FROM role_permissions WHERE role_id = 'activity_admin';
DELETE FROM permissions WHERE id IN (
    'activity.manage', 'activity.publish', 'activity.registration.manage',
    'activity.attendance.manage', 'activity.audit.read'
);
DELETE FROM roles WHERE id = 'activity_admin';

ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_check CHECK (
    (role_id = 'membership_admin' AND permission_id IN ('membership.read', 'membership.status.manage',
        'department.assignment.manage', 'audit.membership.read', 'invitation.read', 'invitation.create', 'invitation.revoke')) OR
    (role_id = 'access_admin' AND permission_id IN ('rbac.catalog.read', 'rbac.assignment.read',
        'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read'))
);
ALTER TABLE permissions DROP CONSTRAINT permissions_id_check;
ALTER TABLE permissions ADD CONSTRAINT permissions_id_check CHECK (id IN (
    'membership.read', 'membership.status.manage', 'department.assignment.manage', 'audit.membership.read',
    'invitation.read', 'invitation.create', 'invitation.revoke',
    'rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read'
));
ALTER TABLE roles DROP CONSTRAINT roles_check;
ALTER TABLE roles ADD CONSTRAINT roles_check CHECK (
    (id = 'access_admin' AND NOT requires_active_member AND NOT web_delegable) OR
    (id = 'membership_admin' AND requires_active_member AND web_delegable)
);

COMMIT;
