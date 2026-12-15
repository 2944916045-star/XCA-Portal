BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

ALTER TABLE invitations
    ADD COLUMN account_type text NOT NULL DEFAULT 'portal',
    ADD COLUMN department_slugs text[] NOT NULL DEFAULT '{}',
    ADD COLUMN approval_assignment_id uuid REFERENCES role_assignments(id),
    ADD CONSTRAINT invitations_preset_check CHECK (
        (account_type = 'portal' AND department_slugs = '{}' AND approval_assignment_id IS NULL) OR
        (account_type = 'member' AND request_id IS NOT NULL AND approval_assignment_id IS NOT NULL)),
    ADD CONSTRAINT invitations_departments_check CHECK ((
        cardinality(department_slugs) <= 4 AND
        department_slugs <@ ARRAY['ai','events','hardware','networks'] AND
        (cardinality(department_slugs) = 0 OR (array_ndims(department_slugs) = 1 AND array_lower(department_slugs, 1) = 1)) AND
        (cardinality(department_slugs) < 2 OR department_slugs[1] COLLATE "C" < department_slugs[2]) AND
        (cardinality(department_slugs) < 3 OR department_slugs[2] COLLATE "C" < department_slugs[3]) AND
        (cardinality(department_slugs) < 4 OR department_slugs[3] COLLATE "C" < department_slugs[4])
    ) IS TRUE);

-- Only the grant in force at issuance can authorize activation, even after a fresh grant to the same account.
-- 激活只认创建邀请时有效的那条授权，同一账户重新获得授权也不能替代原记录。
CREATE FUNCTION invitation_guard_preset() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    creator uuid;
    approval uuid;
    granted integer;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.account_type, NEW.department_slugs, NEW.approval_assignment_id) IS DISTINCT FROM
           (OLD.account_type, OLD.department_slugs, OLD.approval_assignment_id) OR
           (OLD.account_type = 'member' AND (NEW.id, NEW.request_id, NEW.email, NEW.login_name, NEW.display_name, NEW.token_digest)
            IS DISTINCT FROM (OLD.id, OLD.request_id, OLD.email, OLD.login_name, OLD.display_name, OLD.token_digest)) THEN
            RAISE EXCEPTION 'invitation approval cannot be rewritten' USING ERRCODE = 'check_violation';
        END IF;
        IF OLD.account_type <> 'member' OR NEW.used_at IS NULL OR OLD.used_at IS NOT NULL THEN
            RETURN NEW;
        END IF;
        IF NOT OLD.active_slot OR OLD.expires_at <= statement_timestamp() THEN
            RAISE EXCEPTION 'member invitation is no longer active' USING ERRCODE = 'check_violation';
        END IF;
        SELECT actor_id INTO creator FROM audit_events WHERE invitation_id = OLD.id
            AND operation = 'invitation.created' AND actor_source = 'web';
    ELSE
        IF NEW.account_type <> 'member' THEN
            RETURN NEW;
        END IF;
        creator := nullif(current_setting('xca.actor_id', true), '')::uuid;
        IF NEW.approval_assignment_id IS NOT NULL OR NOT NEW.active_slot OR NEW.request_id IS NULL OR
           creator IS NULL OR nullif(current_setting('xca.operator', true), '') IS NOT NULL OR
           nullif(btrim(current_setting('xca.reason', true)), '') IS NULL THEN
            RAISE EXCEPTION 'member invitation requires web approval' USING ERRCODE = 'check_violation';
        END IF;
    END IF;

    SELECT a.id INTO approval FROM users u
        JOIN memberships m ON m.user_id = u.id AND m.status = 'active'
        JOIN role_assignments a ON a.user_id = u.id AND a.scope = 'global' AND a.revoked_at IS NULL
        JOIN roles r ON r.id = a.role_id AND r.requires_active_member AND r.web_delegable
        WHERE u.id = creator AND u.status = 'active' AND a.role_id = 'membership_admin'
        FOR SHARE OF u, m, a;
    IF approval IS NULL OR (TG_OP = 'UPDATE' AND approval IS DISTINCT FROM OLD.approval_assignment_id) THEN
        RAISE EXCEPTION 'member invitation approval unavailable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.approval_assignment_id := approval;

    PERFORM 1 FROM role_permissions WHERE role_id = 'membership_admin' AND
        (permission_id IN ('invitation.create', 'membership.status.manage') OR
         (cardinality(NEW.department_slugs) > 0 AND permission_id = 'department.assignment.manage')) FOR SHARE;
    GET DIAGNOSTICS granted = ROW_COUNT;
    IF granted <> 2 + (cardinality(NEW.department_slugs) > 0)::int OR
       NEW.department_slugs IS DISTINCT FROM ARRAY(SELECT slug FROM departments
           WHERE slug = ANY(NEW.department_slugs) ORDER BY slug COLLATE "C" FOR KEY SHARE) THEN
        RAISE EXCEPTION 'member invitation permissions or departments unavailable' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER invitation_guard_preset BEFORE INSERT OR UPDATE ON invitations
    FOR EACH ROW EXECUTE FUNCTION invitation_guard_preset();

-- Reopening or transferring a referenced grant would also transfer all outstanding approvals.
-- 重新打开或转移已被引用的授权会连带转移尚未使用的邀请审批。
CREATE FUNCTION invitation_preserve_approval() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF EXISTS (SELECT FROM invitations WHERE approval_assignment_id = OLD.id) THEN
        RAISE EXCEPTION 'invitation approval grant cannot be rewritten' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER invitation_preserve_approval BEFORE UPDATE ON role_assignments
    FOR EACH ROW WHEN (OLD.role_id = 'membership_admin' AND (
        (OLD.user_id, OLD.role_id, OLD.scope, OLD.granted_by, OLD.grant_source, OLD.grant_operator, OLD.grant_reason, OLD.granted_at)
        IS DISTINCT FROM
        (NEW.user_id, NEW.role_id, NEW.scope, NEW.granted_by, NEW.grant_source, NEW.grant_operator, NEW.grant_reason, NEW.granted_at)
        OR (OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at)))
    EXECUTE FUNCTION invitation_preserve_approval();

-- The caller records consumption before provisioning, so an older binary must fail at commit rather than skip membership.
-- 调用方先消费邀请再建立成员关系，旧版程序若漏建成员关系，必须在提交时回滚。
CREATE FUNCTION invitation_require_membership() RETURNS trigger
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
    IF activation IS NULL OR NOT EXISTS (
        SELECT FROM users u JOIN memberships m ON m.user_id = u.id
        WHERE u.id = NEW.user_id AND u.status = 'active' AND m.status = 'active'
          AND (u.email, u.login_name, u.display_name) = (NEW.email, NEW.login_name, NEW.display_name)
    ) OR NOT EXISTS (
        SELECT FROM membership_status_history p JOIN membership_status_history a ON a.user_id = p.user_id AND a.id > p.id
        WHERE p.user_id = NEW.user_id AND p.previous_status IS NULL AND p.status = 'pending'
          AND a.previous_status = 'pending' AND a.status = 'active'
    ) OR NOT EXISTS (
        SELECT FROM audit_events WHERE correlation_id = activation AND target_user_id = NEW.user_id
          AND actor_source = 'web' AND actor_id = creator AND reason = approval_reason
        HAVING count(*) FILTER (WHERE operation = 'membership.created' AND after_state = 'pending') = 1
           AND count(*) FILTER (WHERE operation = 'membership.status_changed' AND before_state = 'pending' AND after_state = 'active') = 1
    ) OR NEW.department_slugs IS DISTINCT FROM ARRAY(
        SELECT CASE WHEN e.id IS NOT NULL THEN d.department_slug END FROM membership_departments d
        LEFT JOIN audit_events e ON e.department_assignment_id = d.id AND e.correlation_id = activation
          AND e.target_user_id = NEW.user_id AND e.operation = 'department.assigned' AND e.actor_source = 'web'
          AND e.actor_id = creator AND e.reason = approval_reason
        WHERE d.user_id = NEW.user_id AND d.ended_at IS NULL ORDER BY d.department_slug COLLATE "C"
    ) THEN
        RAISE EXCEPTION 'member invitation activation is incomplete' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END;
$$;
CREATE CONSTRAINT TRIGGER invitation_require_membership AFTER UPDATE OF used_at ON invitations
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
    WHEN (NEW.account_type = 'member' AND OLD.used_at IS NULL AND NEW.used_at IS NOT NULL)
    EXECUTE FUNCTION invitation_require_membership();

-- Preserve existing readers and only narrow principals that already write invitations.
-- 保留原有读取权限，只收窄已有邀请写入权限的角色。
REVOKE ALL ON FUNCTION invitation_guard_preset(), invitation_preserve_approval(), invitation_require_membership() FROM PUBLIC;
REVOKE INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER ON invitations FROM PUBLIC;
DO $$
DECLARE
    principal record;
BEGIN
    FOR principal IN SELECT r.rolname, bool_or(a.privilege_type = 'UPDATE') AS can_update
        FROM pg_class c, LATERAL aclexplode(c.relacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE c.oid = 'invitations'::regclass AND a.grantee <> c.relowner
          AND a.privilege_type IN ('UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER') GROUP BY r.rolname
    LOOP
        EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER ON invitations FROM %I', principal.rolname);
        IF principal.can_update THEN
            EXECUTE format('GRANT UPDATE (active_slot, used_at, revoked_at, user_id) ON invitations TO %I', principal.rolname);
        END IF;
    END LOOP;
    FOR principal IN SELECT col.attname, r.rolname FROM pg_class c JOIN pg_attribute col ON col.attrelid = c.oid,
        LATERAL aclexplode(col.attacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE c.oid = 'invitations'::regclass AND a.grantee <> c.relowner AND a.privilege_type = 'UPDATE'
          AND col.attname NOT IN ('active_slot', 'used_at', 'revoked_at', 'user_id')
    LOOP
        EXECUTE format('REVOKE UPDATE (%I) ON invitations FROM %I', principal.attname, principal.rolname);
    END LOOP;
    FOR principal IN SELECT f.proname, r.rolname FROM pg_proc f,
        LATERAL aclexplode(f.proacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE f.oid IN ('invitation_guard_preset()'::regprocedure, 'invitation_preserve_approval()'::regprocedure,
            'invitation_require_membership()'::regprocedure) AND a.grantee <> f.proowner
    LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %I() FROM %I', principal.proname, principal.rolname);
    END LOOP;
END;
$$;

COMMIT;
