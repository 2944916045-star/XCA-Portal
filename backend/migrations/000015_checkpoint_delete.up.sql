BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

ALTER TABLE activity_audit_events DROP CONSTRAINT activity_audit_events_operation_check;
ALTER TABLE activity_audit_events ADD CONSTRAINT activity_audit_events_operation_check CHECK (operation IN (
    'activity.created', 'activity.updated', 'activity.published', 'activity.completed',
    'activity.cancelled', 'activity.archived',
    'activity.organizer.added', 'activity.organizer.revoked',
    'activity.registration.adjusted',
    'activity.checkpoint.created', 'activity.checkpoint.updated', 'activity.checkpoint.deleted',
    'activity.pulse.opened', 'activity.pulse.paused', 'activity.pulse.resumed', 'activity.pulse.closed',
    'activity.pulse.projection_rotated', 'activity.pulse.projection_revoked',
    'activity.attendance.manual_recorded', 'activity.attendance.revoked', 'activity.attendance.corrected',
    'activity.export.generated', 'activity.category.created', 'activity.category.updated'
));

CREATE FUNCTION activity_audit_checkpoint_delete() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    corr uuid := nullif(current_setting('xca.correlation_id', true), '')::uuid;
BEGIN
    IF corr IS NULL THEN
        corr := gen_random_uuid();
        PERFORM set_config('xca.correlation_id', corr::text, true);
    END IF;
    INSERT INTO activity_audit_events (
        correlation_id, operation, actor_source, actor_id, activity_id,
        target_type, target_id, before_state, after_state
    ) VALUES (
        corr, 'activity.checkpoint.deleted', 'web', nullif(current_setting('xca.actor_id', true), '')::uuid,
        OLD.activity_id, 'checkpoint', OLD.id, OLD.kind, 'deleted'
    );
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION activity_audit_checkpoint_delete() FROM PUBLIC;
CREATE TRIGGER audit_activity_checkpoint_delete AFTER DELETE ON activity_checkpoints
    FOR EACH ROW EXECUTE FUNCTION activity_audit_checkpoint_delete();

COMMIT;
