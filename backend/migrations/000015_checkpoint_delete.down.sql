BEGIN;

DO $$
BEGIN
    IF EXISTS (SELECT FROM activity_audit_events WHERE operation = 'activity.checkpoint.deleted') THEN
        RAISE EXCEPTION 'cannot downgrade while checkpoint deletion audit records exist';
    END IF;
END;
$$;

DROP TRIGGER audit_activity_checkpoint_delete ON activity_checkpoints;
DROP FUNCTION activity_audit_checkpoint_delete();

ALTER TABLE activity_audit_events DROP CONSTRAINT activity_audit_events_operation_check;
ALTER TABLE activity_audit_events ADD CONSTRAINT activity_audit_events_operation_check CHECK (operation IN (
    'activity.created', 'activity.updated', 'activity.published', 'activity.completed',
    'activity.cancelled', 'activity.archived',
    'activity.organizer.added', 'activity.organizer.revoked',
    'activity.registration.adjusted',
    'activity.checkpoint.created', 'activity.checkpoint.updated',
    'activity.pulse.opened', 'activity.pulse.paused', 'activity.pulse.resumed', 'activity.pulse.closed',
    'activity.pulse.projection_rotated', 'activity.pulse.projection_revoked',
    'activity.attendance.manual_recorded', 'activity.attendance.revoked', 'activity.attendance.corrected',
    'activity.export.generated', 'activity.category.created', 'activity.category.updated'
));

COMMIT;
