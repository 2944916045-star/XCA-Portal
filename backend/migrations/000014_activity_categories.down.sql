BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- A category audit row records every post-seed creation or rename, even for unused presets.
-- 种入预设后的新增和改名都有审计记录，未关联活动的分类也不能静默丢弃。
LOCK TABLE activities, activity_categories IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM activity_audit_events WHERE target_type = 'category') OR
        EXISTS (SELECT 1 FROM activities WHERE cardinality(categories) <> 1) THEN
        RAISE EXCEPTION 'cannot roll back category changes or multiple categories per activity';
    END IF;
END;
$$;

DROP TRIGGER activities_validate_categories ON activities;
DROP FUNCTION activities_validate_categories();
DROP INDEX activities_categories_gin;
ALTER TABLE activities DROP CONSTRAINT activities_categories_check;
ALTER TABLE activities ALTER COLUMN categories TYPE text USING categories[1];
ALTER TABLE activities RENAME COLUMN categories TO category;
ALTER TABLE activities ADD CONSTRAINT activities_category_check CHECK (
    category IN ('tech_talk', 'workshop', 'competition', 'club_meeting', 'joint_event', 'other')
);
CREATE INDEX activities_category_starts ON activities(category, starts_at DESC, id DESC);

DROP TABLE activity_categories;
DROP FUNCTION activity_categories_preserve_identity();
DROP FUNCTION activity_categories_audit_change();

ALTER TABLE activity_audit_events
    ALTER COLUMN activity_id SET NOT NULL,
    DROP CONSTRAINT activity_audit_events_category_check,
    DROP CONSTRAINT activity_audit_events_operation_check,
    DROP CONSTRAINT activity_audit_events_target_type_check,
    ADD CONSTRAINT activity_audit_events_operation_check CHECK (operation IN (
        'activity.created', 'activity.updated', 'activity.published', 'activity.completed',
        'activity.cancelled', 'activity.archived',
        'activity.organizer.added', 'activity.organizer.revoked',
        'activity.registration.adjusted',
        'activity.checkpoint.created', 'activity.checkpoint.updated',
        'activity.pulse.opened', 'activity.pulse.paused', 'activity.pulse.resumed', 'activity.pulse.closed',
        'activity.pulse.projection_rotated', 'activity.pulse.projection_revoked',
        'activity.attendance.manual_recorded', 'activity.attendance.revoked', 'activity.attendance.corrected',
        'activity.export.generated'
    )),
    ADD CONSTRAINT activity_audit_events_target_type_check CHECK (target_type IN (
        'activity', 'organizer', 'registration', 'checkpoint', 'checkin_session', 'attendance', 'projection_token', 'export'
    ));

COMMIT;
