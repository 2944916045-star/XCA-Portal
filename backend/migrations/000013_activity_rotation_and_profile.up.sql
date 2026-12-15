BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

ALTER TABLE activity_checkpoints
    DROP CONSTRAINT activity_checkpoints_rotation_seconds_check,
    ADD CONSTRAINT activity_checkpoints_rotation_seconds_check CHECK (rotation_seconds BETWEEN 8 AND 120);
ALTER TABLE activity_checkin_sessions
    DROP CONSTRAINT activity_checkin_sessions_rotation_seconds_check,
    ADD CONSTRAINT activity_checkin_sessions_rotation_seconds_check CHECK (rotation_seconds BETWEEN 8 AND 120);

ALTER TABLE account_profiles
    ADD COLUMN college text NOT NULL DEFAULT '',
    ADD COLUMN major text NOT NULL DEFAULT '',
    ADD COLUMN class_name text NOT NULL DEFAULT '',
    ADD CONSTRAINT account_profiles_education_check CHECK (
        (college = '') = (major = '') AND char_length(college) <= 64
        AND char_length(major) <= 64 AND char_length(class_name) <= 64);

ALTER TABLE email_challenges
    ADD COLUMN profile_request bytea,
    ADD CONSTRAINT email_challenges_profile_purpose CHECK (profile_request IS NULL OR
        (octet_length(profile_request) = 32 AND reauth_request IS NULL AND invitation_id IS NULL AND user_id IS NOT NULL));

COMMIT;
