BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Recheck under the table locks; a migration must never choose a first global administrator.
-- 持有表锁后复核升级条件，迁移不得代替运维人员指定首位全局管理员。
LOCK TABLE roles, users, memberships, role_assignments, invitations IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM role_assignments a JOIN users u ON u.id = a.user_id
        WHERE a.role_id = 'access_admin' AND a.revoked_at IS NULL AND u.status = 'active')
    AND NOT EXISTS (SELECT FROM role_assignments a JOIN users u ON u.id = a.user_id
        JOIN memberships m ON m.user_id = u.id WHERE u.status = 'active' AND m.status = 'active'
        AND a.scope = 'global' AND a.revoked_at IS NULL AND a.role_id IN ('access_admin','activity_admin','membership_admin')
        GROUP BY a.user_id HAVING count(*) = 3) THEN
        RAISE EXCEPTION 'legacy access requires offline rbac recover before migration 000012' USING ERRCODE = 'check_violation';
    END IF;
END;
$$;

UPDATE role_assignments a SET revoked_at = greatest(clock_timestamp(), a.granted_at), revoke_source = 'cli',
    revoke_operator = 'migration-v12', revoke_reason = 'close incomplete legacy access'
WHERE a.role_id = 'access_admin' AND a.revoked_at IS NULL AND NOT EXISTS (
    SELECT FROM users u JOIN memberships m ON m.user_id = u.id JOIN role_assignments other ON other.user_id = u.id
    WHERE u.id = a.user_id AND u.status = 'active' AND m.status = 'active' AND other.scope = 'global'
        AND other.revoked_at IS NULL AND other.role_id IN ('activity_admin','membership_admin') HAVING count(*) = 2);

ALTER TABLE roles DROP CONSTRAINT roles_check;
UPDATE roles SET requires_active_member = true WHERE id = 'access_admin';
ALTER TABLE roles ADD CONSTRAINT roles_check CHECK (requires_active_member AND (
    (id = 'access_admin' AND NOT web_delegable) OR (id IN ('membership_admin','activity_admin') AND web_delegable)));
ALTER TABLE role_assignments
    DROP CONSTRAINT role_assignments_web_grant_check,
    DROP CONSTRAINT role_assignments_web_revoke_check,
    ADD CONSTRAINT role_assignments_web_grant_check CHECK (grant_source <> 'web' OR
        (role_id IN ('membership_admin','activity_admin','access_admin') AND granted_by <> user_id)),
    ADD CONSTRAINT role_assignments_web_revoke_check CHECK (revoke_source IS DISTINCT FROM 'web' OR
        (role_id IN ('membership_admin','activity_admin','access_admin') AND revoked_by <> user_id));

ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('oidc_reauth', 'activity_checkin', 'rbac_full_admin', 'invitation_full_admin')
        AND NOT verified_by_otp AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$') OR
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke',
        'activity_cancel', 'activity_archive', 'activity_organizer', 'activity_attendance_override')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL))
);

-- The two ordinary grants must precede access, including during bootstrap and recovery.
-- 即使是初始化和恢复，也须先写入两项普通角色分配，再授予角色管理员。
CREATE FUNCTION rbac_guard_assignment() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    actor uuid;
    required_permission text;
     grants integer;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (OLD.id, OLD.user_id, OLD.role_id, OLD.scope, OLD.granted_by, OLD.grant_operator,
            OLD.grant_source, OLD.grant_reason, OLD.granted_at) IS DISTINCT FROM
           (NEW.id, NEW.user_id, NEW.role_id, NEW.scope, NEW.granted_by, NEW.grant_operator,
            NEW.grant_source, NEW.grant_reason, NEW.granted_at) OR
           (OLD.revoked_at IS NOT NULL AND OLD IS DISTINCT FROM NEW) THEN
            RAISE EXCEPTION 'role assignment history cannot be rewritten' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.revoked_at IS NULL OR OLD.revoked_at IS NOT NULL OR NEW.revoke_source <> 'web' THEN
            RETURN NEW;
        END IF;
        IF NEW.role_id = 'access_admin' AND pg_trigger_depth() = 1 THEN
            RAISE EXCEPTION 'access cannot be revoked directly on the web' USING ERRCODE = 'check_violation';
        END IF;
        actor := NEW.revoked_by;
        required_permission := 'rbac.assignment.revoke';
    ELSE
        IF NEW.revoked_at IS NOT NULL THEN
            RAISE EXCEPTION 'new assignments must be open' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.grant_source <> 'web' AND NEW.role_id <> 'access_admin' THEN
            RETURN NEW;
        END IF;
        actor := NEW.granted_by;
        required_permission := 'rbac.assignment.grant';
    END IF;

    PERFORM FROM roles WHERE id = 'access_admin' FOR UPDATE;
    IF TG_OP = 'INSERT' THEN
        PERFORM FROM users u JOIN memberships m ON m.user_id = u.id
            WHERE u.id = NEW.user_id AND u.status = 'active' AND m.status = 'active' FOR SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'ineligible role recipient' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.role_id = 'access_admin' THEN
            PERFORM FROM role_assignments WHERE user_id = NEW.user_id AND role_id IN ('membership_admin','activity_admin')
                AND scope = 'global' AND revoked_at IS NULL FOR SHARE;
            GET DIAGNOSTICS grants = ROW_COUNT;
            IF grants <> 2 THEN
                RAISE EXCEPTION 'access requires both ordinary grants' USING ERRCODE = 'check_violation';
            END IF;
        END IF;
    END IF;
    IF actor IS NOT NULL THEN
        PERFORM FROM users u JOIN memberships m ON m.user_id = u.id
            JOIN role_permissions p ON p.role_id = 'access_admin' AND p.permission_id = required_permission
            JOIN role_assignments a ON a.user_id = u.id AND a.scope = 'global' AND a.revoked_at IS NULL
            WHERE u.id = actor AND u.status = 'active' AND m.status = 'active'
                AND a.role_id IN ('access_admin','activity_admin','membership_admin') FOR SHARE;
        GET DIAGNOSTICS grants = ROW_COUNT;
        IF grants <> 3 THEN
            RAISE EXCEPTION 'web role changes require a global administrator' USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER rbac_guard_assignment BEFORE INSERT OR UPDATE ON role_assignments
    FOR EACH ROW EXECUTE FUNCTION rbac_guard_assignment();

-- A single directory lock serializes all three paths; lock the surviving grants too for snapshot transactions.
-- 三条失权路径共用同一目录锁，另锁定保留的授权，防止快照事务依据过期记录放行。
CREATE FUNCTION rbac_guard_last_full() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    subject uuid;
BEGIN
    IF TG_TABLE_NAME = 'users' THEN
        subject := OLD.id;
    ELSE
        subject := OLD.user_id;
    END IF;
    IF TG_TABLE_NAME = 'memberships' THEN
        IF TG_OP = 'DELETE' OR NEW.user_id <> OLD.user_id OR (OLD.status = 'active' AND NEW.status = 'pending') THEN
            RAISE EXCEPTION 'membership identity or history cannot be rewritten' USING ERRCODE = 'check_violation';
        END IF;
        IF OLD.status <> 'active' OR NEW.status = 'active' THEN
            RETURN NEW;
        END IF;
    END IF;

    PERFORM FROM roles WHERE id = 'access_admin' FOR UPDATE;
    IF EXISTS (SELECT FROM role_assignments a JOIN users u ON u.id = a.user_id JOIN memberships m ON m.user_id = u.id
        WHERE a.user_id = subject AND u.status = 'active' AND m.status = 'active' AND a.scope = 'global'
        AND a.revoked_at IS NULL AND a.role_id IN ('access_admin','activity_admin','membership_admin') HAVING count(*) = 3)
    AND NOT EXISTS (
        SELECT FROM role_assignments a JOIN users u ON u.id = a.user_id JOIN memberships m ON m.user_id = a.user_id
        JOIN role_assignments b ON b.user_id = a.user_id AND b.role_id = 'activity_admin' AND b.revoked_at IS NULL
        JOIN role_assignments c ON c.user_id = a.user_id AND c.role_id = 'membership_admin' AND c.revoked_at IS NULL
        WHERE a.role_id = 'access_admin' AND a.revoked_at IS NULL AND a.user_id <> subject
            AND u.status = 'active' AND m.status = 'active' FOR SHARE) THEN
        RAISE EXCEPTION 'last_full_admin' USING ERRCODE = 'check_violation', CONSTRAINT = 'last_full_admin';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER rbac_guard_last_full BEFORE UPDATE OF revoked_at ON role_assignments
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION rbac_guard_last_full();
CREATE TRIGGER rbac_guard_last_full BEFORE UPDATE OF status ON users
    FOR EACH ROW WHEN (OLD.status = 'active' AND NEW.status <> 'active') EXECUTE FUNCTION rbac_guard_last_full();
CREATE TRIGGER rbac_guard_last_full BEFORE UPDATE OF status, user_id OR DELETE ON memberships
    FOR EACH ROW EXECUTE FUNCTION rbac_guard_last_full();

-- AFTER sees the whole statement, so a multi-row lifecycle revocation never updates a row still in its own write set.
-- 后置触发器可见整条语句的结果，生命周期批量撤销时不会重复更新本次写入的分配。
CREATE FUNCTION rbac_end_access() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE role_assignments SET revoked_at = greatest(clock_timestamp(), granted_at), revoked_by = NEW.revoked_by,
        revoke_source = NEW.revoke_source, revoke_reason = NEW.revoke_reason, revoke_operator = NEW.revoke_operator
    WHERE user_id = NEW.user_id AND role_id = 'access_admin' AND revoked_at IS NULL;
    RETURN NULL;
END;
$$;
CREATE TRIGGER rbac_end_access AFTER UPDATE OF revoked_at ON role_assignments
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL AND NEW.role_id IN ('membership_admin','activity_admin'))
    EXECUTE FUNCTION rbac_end_access();

CREATE FUNCTION rbac_end_account_assignments() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE role_assignments SET revoked_at = greatest(clock_timestamp(), granted_at), revoke_source = 'account_lifecycle',
        revoke_reason = coalesce(nullif(current_setting('xca.reason', true), ''), 'account disabled'),
        revoke_operator = coalesce(nullif(current_setting('xca.operator', true), ''), session_user)
    WHERE user_id = NEW.id AND revoked_at IS NULL;
    RETURN NULL;
END;
$$;
CREATE TRIGGER rbac_end_account_assignments AFTER UPDATE OF status ON users
    FOR EACH ROW WHEN (OLD.status = 'active' AND NEW.status = 'disabled') EXECUTE FUNCTION rbac_end_account_assignments();

ALTER TABLE invitations
    ADD COLUMN roles text[] NOT NULL DEFAULT '{}',
    ADD COLUMN approval_access_id uuid REFERENCES role_assignments(id),
    ADD COLUMN approval_activity_id uuid REFERENCES role_assignments(id),
    ADD CONSTRAINT invitations_roles_check CHECK (
        (roles = '{}' AND approval_access_id IS NULL AND approval_activity_id IS NULL) OR
        (account_type = 'member' AND approval_access_id IS NOT NULL AND approval_activity_id IS NOT NULL AND roles IN (
            ARRAY['membership_admin'], ARRAY['activity_admin'], ARRAY['activity_admin','membership_admin'],
            ARRAY['access_admin','activity_admin','membership_admin'])));

-- The v11 guard runs first and has already locked the creator, active membership and original membership grant.
-- 先由 v11 触发器锁定创建者、有效成员关系和原始内容管理员分配。
CREATE FUNCTION invitation_guard_roles() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    access_id uuid;
    activity_id uuid;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.roles, NEW.approval_access_id, NEW.approval_activity_id) IS DISTINCT FROM
           (OLD.roles, OLD.approval_access_id, OLD.approval_activity_id) THEN
            RAISE EXCEPTION 'invitation roles cannot be rewritten' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.used_at IS NULL OR OLD.used_at IS NOT NULL THEN
            RETURN NEW;
        END IF;
    ELSIF NEW.approval_access_id IS NOT NULL OR NEW.approval_activity_id IS NOT NULL THEN
        RAISE EXCEPTION 'approval identifiers are server managed' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.roles = '{}' THEN
        RETURN NEW;
    END IF;
    SELECT a.id, b.id INTO access_id, activity_id FROM role_assignments original
        JOIN role_assignments a ON a.user_id = original.user_id AND a.role_id = 'access_admin'
        JOIN role_assignments b ON b.user_id = original.user_id AND b.role_id = 'activity_admin'
        JOIN role_permissions p ON p.role_id = a.role_id AND p.permission_id = 'rbac.assignment.grant'
        WHERE original.id = NEW.approval_assignment_id AND a.scope = 'global' AND b.scope = 'global'
            AND a.revoked_at IS NULL AND b.revoked_at IS NULL FOR SHARE OF a, b, p;
    IF NOT FOUND OR (TG_OP = 'UPDATE' AND (access_id, activity_id) IS DISTINCT FROM
        (OLD.approval_access_id, OLD.approval_activity_id)) THEN
        RAISE EXCEPTION 'invitation role approval unavailable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.approval_access_id := access_id;
    NEW.approval_activity_id := activity_id;
    RETURN NEW;
END;
$$;
CREATE TRIGGER invitation_guard_roles BEFORE INSERT OR UPDATE ON invitations
    FOR EACH ROW EXECUTE FUNCTION invitation_guard_roles();

-- Compare both live assignments and grant events; issuing an extra grant and revoking it is not an exact activation.
-- 同时核对生效分配与授予审计，多授予后再撤销也不符合邀请审批。
CREATE FUNCTION invitation_require_roles() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    creator uuid;
    approval_reason text;
    activation uuid;
BEGIN
    SELECT issued.actor_id, issued.reason, consumed.correlation_id INTO creator, approval_reason, activation
        FROM audit_events issued JOIN audit_events consumed USING (invitation_id)
        WHERE issued.invitation_id = NEW.id AND issued.operation = 'invitation.created' AND issued.actor_source = 'web'
          AND consumed.operation = 'invitation.used' AND consumed.target_user_id = NEW.user_id;
    IF activation IS NULL OR NEW.roles IS DISTINCT FROM ARRAY(
        SELECT CASE WHEN e.id IS NOT NULL THEN a.role_id END FROM role_assignments a
        LEFT JOIN audit_events e ON e.role_assignment_id = a.id AND e.role_id = a.role_id AND e.operation = 'role.granted'
            AND e.correlation_id = activation AND e.target_user_id = NEW.user_id AND e.actor_source = 'web'
            AND e.actor_id = creator AND e.reason = approval_reason
        WHERE a.user_id = NEW.user_id AND a.revoked_at IS NULL ORDER BY a.role_id COLLATE "C"
    ) OR cardinality(NEW.roles) <> (SELECT count(*) FROM audit_events WHERE correlation_id = activation
        AND target_user_id = NEW.user_id AND operation IN ('role.granted','role.bootstrap','role.recover'))
    OR (NEW.roles <> '{}' AND 3 <> (SELECT count(*) FROM role_assignments WHERE user_id = creator
        AND id IN (NEW.approval_assignment_id, NEW.approval_activity_id, NEW.approval_access_id) AND revoked_at IS NULL)) THEN
        RAISE EXCEPTION 'invitation role activation is incomplete' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;
CREATE CONSTRAINT TRIGGER invitation_require_roles AFTER UPDATE OF used_at ON invitations
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
    WHEN (NEW.account_type = 'member' AND OLD.used_at IS NULL AND NEW.used_at IS NOT NULL)
    EXECUTE FUNCTION invitation_require_roles();

-- Keep existing reader grants and reduce table writers to transition columns and the identifiers needed for row locks.
-- 保留原有读取权限，将表级写权限收窄到状态转换列和行锁所需的标识列。
REVOKE ALL ON FUNCTION rbac_guard_assignment(), rbac_guard_last_full(), rbac_end_access(),
    rbac_end_account_assignments(), invitation_guard_roles(), invitation_require_roles() FROM PUBLIC;
REVOKE UPDATE, DELETE, TRUNCATE, TRIGGER, REFERENCES ON roles, permissions, role_permissions, role_assignments FROM PUBLIC;
REVOKE INSERT ON roles, permissions, role_permissions, role_assignments FROM PUBLIC;
DO $$
DECLARE
    principal record;
BEGIN
    FOR principal IN SELECT f.proname, r.rolname FROM pg_proc f,
        LATERAL aclexplode(f.proacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE f.oid IN ('rbac_guard_assignment()'::regprocedure, 'rbac_guard_last_full()'::regprocedure,
            'rbac_end_access()'::regprocedure, 'rbac_end_account_assignments()'::regprocedure,
            'invitation_guard_roles()'::regprocedure, 'invitation_require_roles()'::regprocedure) AND a.grantee <> f.proowner
    LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %I() FROM %I', principal.proname, principal.rolname);
    END LOOP;
    FOR principal IN SELECT c.relname, r.rolname, bool_or(a.privilege_type = 'UPDATE') AS can_update
        FROM pg_class c, LATERAL aclexplode(c.relacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE c.oid IN ('roles'::regclass, 'permissions'::regclass, 'role_permissions'::regclass, 'role_assignments'::regclass)
            AND a.grantee <> c.relowner GROUP BY c.relname, r.rolname
    LOOP
        EXECUTE format('REVOKE DELETE, TRUNCATE, TRIGGER, REFERENCES ON %I FROM %I', principal.relname, principal.rolname);
        IF principal.can_update THEN
            EXECUTE format('REVOKE UPDATE ON %I FROM %I', principal.relname, principal.rolname);
        END IF;
        IF principal.relname <> 'role_assignments' THEN
            EXECUTE format('REVOKE INSERT ON %I FROM %I', principal.relname, principal.rolname);
        END IF;
        IF principal.can_update AND principal.relname <> 'permissions' THEN
            EXECUTE format('GRANT UPDATE (%s) ON %I TO %I', CASE principal.relname
                WHEN 'roles' THEN 'id' WHEN 'role_permissions' THEN 'role_id'
                ELSE 'revoked_at, revoked_by, revoke_operator, revoke_source, revoke_reason' END, principal.relname, principal.rolname);
        END IF;
    END LOOP;
    FOR principal IN SELECT c.relname, col.attname, r.rolname FROM pg_class c JOIN pg_attribute col ON col.attrelid = c.oid,
        LATERAL aclexplode(col.attacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE c.oid IN ('roles'::regclass, 'permissions'::regclass, 'role_permissions'::regclass, 'role_assignments'::regclass)
            AND a.grantee <> c.relowner AND a.privilege_type = 'UPDATE' AND NOT (
                (c.relname = 'roles' AND col.attname = 'id') OR (c.relname = 'role_permissions' AND col.attname = 'role_id') OR
                (c.relname = 'role_assignments' AND col.attname IN ('revoked_at','revoked_by','revoke_operator','revoke_source','revoke_reason')))
    LOOP
        EXECUTE format('REVOKE UPDATE (%I) ON %I FROM %I', principal.attname, principal.relname, principal.rolname);
    END LOOP;
END;
$$;

COMMIT;
