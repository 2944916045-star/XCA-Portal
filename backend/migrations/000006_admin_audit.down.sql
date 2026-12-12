BEGIN;

DROP TRIGGER membership_preserve_department_interval ON membership_departments;
DROP FUNCTION membership_preserve_department_interval();

DROP TRIGGER audit_account_disable ON users;
DROP TRIGGER audit_role_end ON role_assignments;
DROP TRIGGER audit_role_insert_revoked ON role_assignments;
DROP TRIGGER audit_role_insert ON role_assignments;
DROP TRIGGER audit_department_end ON membership_departments;
DROP TRIGGER audit_department_insert_ended ON membership_departments;
DROP TRIGGER audit_department_insert ON membership_departments;
DROP TRIGGER audit_membership_status ON memberships;
DROP TRIGGER audit_membership_insert ON memberships;
DROP FUNCTION audit_record_change();
DROP TABLE audit_events;
DROP FUNCTION audit_reject_change();
DROP TRIGGER membership_advance_version ON memberships;
DROP FUNCTION membership_advance_version();
ALTER TABLE memberships DROP COLUMN version;

DELETE FROM passkey_step_up WHERE purpose = 'membership_status';
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke') AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$' AND (NOT verified_by_otp OR credential_id IS NULL)));

DELETE FROM role_permissions WHERE permission_id IN ('audit.membership.read', 'audit.rbac.read');
DELETE FROM permissions WHERE id IN ('audit.membership.read', 'audit.rbac.read');
ALTER TABLE permissions DROP CONSTRAINT permissions_id_check;
ALTER TABLE permissions ADD CONSTRAINT permissions_id_check CHECK (id IN ('membership.read', 'membership.status.manage',
    'department.assignment.manage', 'rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke'));
ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_check CHECK (
    (role_id = 'membership_admin' AND permission_id IN ('membership.read', 'membership.status.manage', 'department.assignment.manage')) OR
    (role_id = 'access_admin' AND permission_id IN ('rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke')));

COMMIT;
