BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Recheck under the DDL lock in case a writer raced the migration runner's preflight.
-- 在结构变更锁内再次检查，防止迁移预检后有其他事务写入成员邀请。
LOCK TABLE invitations IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM invitations WHERE account_type = 'member') THEN
        RAISE EXCEPTION 'cannot discard member invitation approvals' USING ERRCODE = 'check_violation';
    END IF;
END;
$$;

DROP TRIGGER invitation_require_membership ON invitations;
DROP TRIGGER invitation_preserve_approval ON role_assignments;
DROP TRIGGER invitation_guard_preset ON invitations;
DROP FUNCTION invitation_require_membership(), invitation_preserve_approval(), invitation_guard_preset();

-- The v10 client only updates the same transition columns, so rollback need not widen any grants.
-- v10 客户端只更新相同的状态转换列，回退无需扩大任何角色的权限。
ALTER TABLE invitations
    DROP COLUMN approval_assignment_id,
    DROP COLUMN department_slugs,
    DROP COLUMN account_type;

COMMIT;
