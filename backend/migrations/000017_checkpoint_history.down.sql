BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);
LOCK TABLE activity_checkpoints IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF EXISTS (SELECT FROM activity_checkpoints WHERE deleted_at IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot downgrade while deleted checkpoints retain history';
    END IF;
END;
$$;

DROP TRIGGER activity_preserve_deleted_checkpoint ON activity_checkpoints;
DROP TRIGGER audit_activity_checkpoint_retire ON activity_checkpoints;
CREATE OR REPLACE TRIGGER audit_activity_checkpoint_update AFTER UPDATE ON activity_checkpoints
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
DROP VIEW activity_current_attendance;
DROP VIEW activity_current_checkpoints;
ALTER TABLE activity_checkpoints DROP COLUMN deleted_at;

COMMIT;
