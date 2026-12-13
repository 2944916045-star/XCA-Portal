BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Preserve D4 data and triggers, but restore an external backup to recover OIDC history after rollback.
-- 保留 D4 数据和触发器，回退后如需恢复 OIDC 历史，必须使用外部备份。
DELETE FROM email_challenges WHERE reauth_request IS NOT NULL;
ALTER TABLE email_challenges DROP COLUMN reauth_request;
DELETE FROM passkey_step_up WHERE purpose='oidc_reauth';
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL)));
DROP TABLE oidc_provider;
DROP FUNCTION oidc_provider_change();
DROP TRIGGER oidc_revoke_account ON users;
DROP TRIGGER oidc_revoke_session ON sessions;
DROP TABLE oidc_tokens, oidc_codes, oidc_requests, oidc_logouts, oidc_sessions, oidc_grants,
    oidc_clients, oidc_keys, oidc_outbox, oidc_audit;
DROP INDEX sessions_oidc_owner;
DROP FUNCTION oidc_revoke(), oidc_audit_change(), oidc_valid_scopes(text[]), oidc_valid_uris(text[]);

COMMIT;
