BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Retain the original rules for session and attendance foreign keys, not for current participation.
-- 保留场次和签到记录引用的原始规则，当前活动只使用未删除的节点。
ALTER TABLE activity_checkpoints ADD COLUMN deleted_at timestamptz;

CREATE VIEW activity_current_checkpoints WITH (security_invoker = true) AS
    SELECT * FROM activity_checkpoints WHERE deleted_at IS NULL;
CREATE VIEW activity_current_attendance WITH (security_invoker = true) AS
    SELECT a.* FROM activity_attendance a
    JOIN activity_current_checkpoints c ON c.id = a.checkpoint_id;

-- A retained deletion emits the same single event as a physical deletion, not a settings change.
-- 保留历史的删除与物理删除记同一种审计事件，不再额外记录设置变更。
CREATE OR REPLACE TRIGGER audit_activity_checkpoint_update AFTER UPDATE ON activity_checkpoints
    FOR EACH ROW WHEN (NEW.deleted_at IS NULL) EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_checkpoint_retire AFTER UPDATE OF deleted_at ON activity_checkpoints
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL)
    EXECUTE FUNCTION activity_audit_checkpoint_delete();
CREATE TRIGGER activity_preserve_deleted_checkpoint BEFORE UPDATE OR DELETE ON activity_checkpoints
    FOR EACH ROW WHEN (OLD.deleted_at IS NOT NULL) EXECUTE FUNCTION audit_reject_change();

COMMIT;
