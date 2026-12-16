BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Close the gap between the runner's preflight and the column drops.
-- 在锁内复核，防止迁移预检之后的写入被回退覆盖。
LOCK TABLE users, account_profiles IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM users WHERE profile_setup_pending)
        OR EXISTS (SELECT FROM account_profiles WHERE real_name <> '') THEN
        RAISE EXCEPTION 'cannot discard pending profile setup or real names' USING ERRCODE = 'check_violation';
    END IF;
END;
$$;

ALTER TABLE account_profiles DROP COLUMN real_name;
ALTER TABLE users DROP COLUMN profile_setup_pending;

COMMIT;
