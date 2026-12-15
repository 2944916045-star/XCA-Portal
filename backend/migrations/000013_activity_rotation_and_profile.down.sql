BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Recheck both domains under lock before dropping profile data or invalidating challenges.
-- 锁内复核签到间隔和学籍资料，防止预检后发生的写入被回退覆盖。
LOCK TABLE activity_checkpoints, activity_checkin_sessions, account_profiles, email_challenges
    IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM account_profiles WHERE college <> '' OR major <> '' OR class_name <> '') THEN
        RAISE EXCEPTION 'cannot discard account education data' USING ERRCODE = 'check_violation';
    END IF;
END;
$$;

ALTER TABLE activity_checkpoints
    DROP CONSTRAINT activity_checkpoints_rotation_seconds_check,
    ADD CONSTRAINT activity_checkpoints_rotation_seconds_check CHECK (rotation_seconds BETWEEN 15 AND 120);
ALTER TABLE activity_checkin_sessions
    DROP CONSTRAINT activity_checkin_sessions_rotation_seconds_check,
    ADD CONSTRAINT activity_checkin_sessions_rotation_seconds_check CHECK (rotation_seconds BETWEEN 15 AND 120);

-- Without the purpose binding an older API could treat profile codes as login codes.
-- 旧版 API 会把失去用途绑定的个人资料验证码当作登录验证码。
DELETE FROM email_challenges WHERE profile_request IS NOT NULL;
ALTER TABLE email_challenges DROP COLUMN profile_request;
ALTER TABLE account_profiles DROP COLUMN college, DROP COLUMN major, DROP COLUMN class_name;

COMMIT;
