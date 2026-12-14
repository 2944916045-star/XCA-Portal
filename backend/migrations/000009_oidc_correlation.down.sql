BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Validate existing rows without fabricating correlation values or cascading from codes to tokens.
-- 直接校验存量记录，不补造关联值，也不通过删除授权码级联删除令牌。
ALTER TABLE oidc_requests
    DROP CONSTRAINT oidc_requests_state_check,
    DROP CONSTRAINT oidc_requests_nonce_check,
    ADD CONSTRAINT oidc_requests_state_check CHECK (state <> ''),
    ADD CONSTRAINT oidc_requests_nonce_check CHECK (nonce <> '');
ALTER TABLE oidc_codes
    DROP CONSTRAINT oidc_codes_nonce_check,
    ADD CONSTRAINT oidc_codes_nonce_check CHECK (nonce <> '');
ALTER TABLE oidc_logouts DROP CONSTRAINT oidc_logouts_state_check;

COMMIT;
