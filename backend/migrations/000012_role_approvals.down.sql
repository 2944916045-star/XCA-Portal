BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Recheck after taking DDL locks; neither approval history nor incompatible proofs and role events may be discarded.
-- 取得结构变更锁后复核，禁止丢弃审批历史、不兼容的证明和角色事件。
LOCK TABLE roles, role_assignments, invitations, passkey_step_up IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM invitations WHERE roles <> '{}') OR
       EXISTS (SELECT FROM role_assignments WHERE role_id = 'access_admin' AND (grant_source = 'web' OR revoke_source = 'web')) OR
       EXISTS (SELECT FROM passkey_step_up WHERE purpose IN ('invitation_full_admin','rbac_full_admin')) THEN
        RAISE EXCEPTION 'cannot discard role invitation, web access or full administrator proof history' USING ERRCODE = 'check_violation';
    END IF;
END;
$$;

DROP TRIGGER invitation_require_roles ON invitations;
DROP TRIGGER invitation_guard_roles ON invitations;
DROP TRIGGER rbac_end_account_assignments ON users;
DROP TRIGGER rbac_end_access ON role_assignments;
DROP TRIGGER rbac_guard_last_full ON users;
DROP TRIGGER rbac_guard_last_full ON memberships;
DROP TRIGGER rbac_guard_last_full ON role_assignments;
DROP TRIGGER rbac_guard_assignment ON role_assignments;
DROP FUNCTION invitation_require_roles(), invitation_guard_roles(), rbac_end_account_assignments(),
    rbac_end_access(), rbac_guard_last_full(), rbac_guard_assignment();

ALTER TABLE invitations DROP COLUMN approval_access_id, DROP COLUMN approval_activity_id, DROP COLUMN roles;
ALTER TABLE roles DROP CONSTRAINT roles_check;
UPDATE roles SET requires_active_member = false WHERE id = 'access_admin';
ALTER TABLE roles ADD CONSTRAINT roles_check CHECK (
    (id = 'access_admin' AND NOT requires_active_member AND NOT web_delegable) OR
    (id = 'membership_admin' AND requires_active_member AND web_delegable) OR
    (id = 'activity_admin' AND requires_active_member AND web_delegable));
ALTER TABLE role_assignments
    DROP CONSTRAINT role_assignments_web_grant_check,
    DROP CONSTRAINT role_assignments_web_revoke_check,
    ADD CONSTRAINT role_assignments_web_grant_check CHECK (
        grant_source <> 'web' OR (role_id IN ('membership_admin', 'activity_admin') AND granted_by <> user_id)),
    ADD CONSTRAINT role_assignments_web_revoke_check CHECK (
        revoke_source IS DISTINCT FROM 'web' OR (role_id IN ('membership_admin', 'activity_admin') AND revoked_by <> user_id));

ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('oidc_reauth', 'activity_checkin') AND NOT verified_by_otp AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$') OR
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke',
        'activity_cancel', 'activity_archive', 'activity_organizer', 'activity_attendance_override')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL))
);

COMMIT;
