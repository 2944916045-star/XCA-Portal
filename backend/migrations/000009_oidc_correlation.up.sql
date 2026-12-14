BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- An absent parameter is the empty string, and the C locale keeps character ranges deterministic.
-- 未提供的参数用空串表示，按 C 排序规则确定字符范围。
ALTER TABLE oidc_requests
    DROP CONSTRAINT oidc_requests_state_check,
    DROP CONSTRAINT oidc_requests_nonce_check,
    ADD CONSTRAINT oidc_requests_state_check CHECK (
        octet_length(state) <= 512 AND state COLLATE "C" !~ '[^ -~]'),
    ADD CONSTRAINT oidc_requests_nonce_check CHECK (
        octet_length(nonce) <= 512 AND nonce COLLATE "C" !~ '[\u0001-\u001F\u007F-\u009F]');
ALTER TABLE oidc_codes
    DROP CONSTRAINT oidc_codes_nonce_check,
    ADD CONSTRAINT oidc_codes_nonce_check CHECK (
        octet_length(nonce) <= 512 AND nonce COLLATE "C" !~ '[\u0001-\u001F\u007F-\u009F]');
ALTER TABLE oidc_logouts
    ADD CONSTRAINT oidc_logouts_state_check CHECK (
        octet_length(state) <= 512 AND state COLLATE "C" !~ '[^ -~]');

COMMIT;
