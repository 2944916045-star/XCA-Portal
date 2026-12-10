BEGIN;

DELETE FROM passkey_step_up WHERE purpose IN ('rbac_grant', 'rbac_revoke');
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up DROP COLUMN verified_by_otp, DROP COLUMN operation_target;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_purpose_check CHECK (purpose IN ('register', 'revoke'));

DROP TRIGGER rbac_end_membership_assignments ON memberships;
DROP FUNCTION rbac_end_membership_assignments();
DROP TABLE role_assignments, role_permissions, permissions, roles;
DROP FUNCTION rbac_preserve_assignment_history();

COMMIT;
