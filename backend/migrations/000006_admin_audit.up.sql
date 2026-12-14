BEGIN;

-- An affiliation changes by opening or closing an interval, never by rewriting its identity or reopening it.
-- 部门归属只通过新建或结束记录变更，不能修改原记录指向的对象或重新打开记录。
CREATE FUNCTION membership_preserve_department_interval() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.id, NEW.user_id, NEW.department_slug, NEW.assigned_at) IS NOT DISTINCT FROM
           (OLD.id, OLD.user_id, OLD.department_slug, OLD.assigned_at) AND
           (OLD.ended_at IS NULL OR OLD.ended_at IS NOT DISTINCT FROM NEW.ended_at) THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'department assignment history cannot be rewritten' USING ERRCODE = 'check_violation';
END;
$$;
CREATE TRIGGER membership_preserve_department_interval BEFORE UPDATE OR DELETE ON membership_departments
    FOR EACH ROW EXECUTE FUNCTION membership_preserve_department_interval();

-- Pin trigger lookups to the migration schema, ahead of temporary objects.
-- 触发器只在迁移指定的模式内查找业务对象，不优先使用临时对象。
SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

ALTER TABLE permissions DROP CONSTRAINT permissions_id_check;
ALTER TABLE permissions ADD CONSTRAINT permissions_id_check CHECK (id IN (
    'membership.read', 'membership.status.manage', 'department.assignment.manage', 'audit.membership.read',
    'rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read'));
ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_check CHECK (
    (role_id = 'membership_admin' AND permission_id IN ('membership.read', 'membership.status.manage',
        'department.assignment.manage', 'audit.membership.read')) OR
    (role_id = 'access_admin' AND permission_id IN ('rbac.catalog.read', 'rbac.assignment.read',
        'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read')));
INSERT INTO permissions VALUES ('audit.membership.read'), ('audit.rbac.read');
INSERT INTO role_permissions VALUES ('membership_admin', 'audit.membership.read'), ('access_admin', 'audit.rbac.read');

ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status') AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$' AND (NOT verified_by_otp OR credential_id IS NULL)));

ALTER TABLE memberships ADD COLUMN version bigint NOT NULL DEFAULT 1
    CONSTRAINT memberships_version_check CHECK (version BETWEEN 1 AND 9007199254740991);
CREATE FUNCTION membership_advance_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.version := 1;
    ELSIF NEW.status IS DISTINCT FROM OLD.status THEN
        NEW.version := OLD.version + 1;
    ELSIF NEW.version IS DISTINCT FROM OLD.version AND NOT
            (pg_trigger_depth() > 1 AND NEW.version = OLD.version + 1) THEN
        RAISE EXCEPTION 'membership version is managed by triggers' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER membership_advance_version BEFORE INSERT OR UPDATE ON memberships
    FOR EACH ROW EXECUTE FUNCTION membership_advance_version();

CREATE TABLE audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    correlation_id uuid NOT NULL,
    upstream_event_id uuid,
    domain text NOT NULL,
    operation text NOT NULL,
    actor_source text NOT NULL,
    actor_id uuid REFERENCES users(id),
    operator text CHECK (char_length(operator) BETWEEN 1 AND 120 AND btrim(operator) <> '' AND operator !~ '[[:cntrl:]]'),
    reason text CHECK (char_length(reason) BETWEEN 1 AND 240 AND btrim(reason) <> '' AND reason !~ '[[:cntrl:]]'),
    target_type text NOT NULL,
    target_user_id uuid NOT NULL REFERENCES users(id),
    department_assignment_id bigint REFERENCES membership_departments(id),
    department_slug text REFERENCES departments(slug),
    role_assignment_id uuid REFERENCES role_assignments(id),
    role_id text REFERENCES roles(id),
    before_state text,
    after_state text NOT NULL,
    UNIQUE (id, target_user_id, correlation_id),
    FOREIGN KEY (upstream_event_id, target_user_id, correlation_id) REFERENCES audit_events(id, target_user_id, correlation_id),
    CHECK (upstream_event_id IS NULL OR (upstream_event_id <> id AND operation IN ('role.revoked', 'department.ended'))),
    CONSTRAINT audit_events_actor_check CHECK (
        (actor_source = 'web' AND actor_id IS NOT NULL AND operator IS NULL AND reason IS NOT NULL) OR
        (actor_source = 'cli' AND actor_id IS NULL AND operator IS NOT NULL AND reason IS NOT NULL) OR
        (actor_source = 'system' AND actor_id IS NULL AND operator IS NULL)),
    CONSTRAINT audit_events_target_check CHECK (
        ((domain = 'membership' AND target_type IN ('membership', 'department_assignment')) OR
         (domain = 'rbac' AND target_type IN ('role_assignment', 'account'))) AND
        (target_type = 'department_assignment') = (department_assignment_id IS NOT NULL) AND
        (target_type = 'department_assignment') = (department_slug IS NOT NULL) AND
        (target_type = 'role_assignment') = (role_assignment_id IS NOT NULL) AND
        (target_type = 'role_assignment') = (role_id IS NOT NULL)),
    CONSTRAINT audit_events_operation_check CHECK ((CASE target_type
        WHEN 'membership' THEN after_state IN ('pending', 'active', 'suspended', 'left') AND
            ((operation = 'membership.created' AND before_state IS NULL) OR
             (operation = 'membership.status_changed' AND before_state IN ('pending', 'active', 'suspended', 'left')
                AND before_state <> after_state))
        WHEN 'department_assignment' THEN
            (operation = 'department.assigned' AND before_state IS NULL AND after_state = 'assigned') OR
            (operation = 'department.ended' AND before_state = 'assigned' AND after_state = 'ended')
        WHEN 'role_assignment' THEN role_id IN ('membership_admin', 'access_admin') AND reason IS NOT NULL AND (
            (operation = 'role.granted' AND actor_source IN ('web', 'cli') AND before_state IS NULL AND after_state = 'granted') OR
            (operation IN ('role.bootstrap', 'role.recover') AND role_id = 'access_admin' AND actor_source = 'cli'
                AND before_state IS NULL AND after_state = 'granted') OR
            (operation = 'role.revoked' AND before_state = 'granted' AND after_state = 'revoked'))
        WHEN 'account' THEN operation = 'account.disabled' AND before_state = 'active' AND after_state = 'disabled'
        ELSE false END) IS TRUE)
);
CREATE INDEX audit_events_domain_time ON audit_events(domain, occurred_at DESC, id DESC);
CREATE INDEX audit_events_target_time ON audit_events(target_user_id, domain, occurred_at DESC, id DESC);
CREATE INDEX audit_events_actor_time ON audit_events(actor_id, domain, occurred_at DESC, id DESC) WHERE actor_id IS NOT NULL;
CREATE INDEX audit_events_operation_time ON audit_events(operation, occurred_at DESC, id DESC);
CREATE INDEX audit_events_correlation ON audit_events(correlation_id, domain, occurred_at DESC, id DESC);

CREATE FUNCTION audit_reject_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit history is append-only' USING ERRCODE = 'check_violation';
END;
$$;
CREATE TRIGGER audit_events_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON audit_events
    FOR EACH STATEMENT EXECUTE FUNCTION audit_reject_change();
ALTER TABLE audit_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY audit_events_read ON audit_events FOR SELECT USING (true);

-- Deployment role names vary; remove inherited default write grants without touching reader grants.
-- 各环境的角色名不同，此处撤回默认赋予的写权限，保留原有读取权限。
REVOKE ALL ON audit_events FROM PUBLIC;
DO $$
DECLARE reader name;
BEGIN
    FOR reader IN SELECT DISTINCT r.rolname FROM pg_class c, LATERAL aclexplode(c.relacl) a
        JOIN pg_roles r ON r.oid = a.grantee WHERE c.oid = 'audit_events'::regclass AND a.grantee <> c.relowner
    LOOP
        EXECUTE format('REVOKE INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER ON audit_events FROM %I', reader);
    END LOOP;
END;
$$;

CREATE FUNCTION audit_record_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    e audit_events%ROWTYPE;
    parent_map_key text;
    parent_map jsonb;
    parent_state text;
BEGIN
    e.operation := TG_ARGV[0];
    e.correlation_id := nullif(current_setting('xca.correlation_id', true), '')::uuid;
    IF e.correlation_id IS NULL THEN
        e.correlation_id := gen_random_uuid();
        PERFORM set_config('xca.correlation_id', e.correlation_id::text, true);
    END IF;

    IF TG_TABLE_NAME = 'role_assignments' THEN
        e.domain := 'rbac';
        e.target_type := 'role_assignment';
        e.target_user_id := NEW.user_id;
        e.role_assignment_id := NEW.id;
        e.role_id := NEW.role_id;
        IF e.operation = 'role.granted' THEN
            e.operation := CASE NEW.grant_source WHEN 'cli_bootstrap' THEN 'role.bootstrap'
                WHEN 'cli_recover' THEN 'role.recover' ELSE 'role.granted' END;
            e.after_state := 'granted';
            e.actor_id := NEW.granted_by;
            e.operator := NEW.grant_operator;
            e.reason := NEW.grant_reason;
        ELSE
            e.before_state := 'granted';
            e.after_state := 'revoked';
            e.actor_id := NEW.revoked_by;
            e.operator := NEW.revoke_operator;
            e.reason := NEW.revoke_reason;
            parent_map_key := CASE NEW.revoke_source WHEN 'membership_lifecycle' THEN 'xca.membership_parents'
                WHEN 'account_lifecycle' THEN 'xca.account_parents' END;
        END IF;
    ELSE
        e.actor_id := nullif(current_setting('xca.actor_id', true), '')::uuid;
        e.operator := nullif(current_setting('xca.operator', true), '');
        e.reason := nullif(current_setting('xca.reason', true), '');
        IF TG_TABLE_NAME = 'users' THEN
            e.domain := 'rbac';
            e.target_type := 'account';
            e.target_user_id := NEW.id;
            e.before_state := OLD.status;
            e.after_state := NEW.status;
        ELSE
            e.domain := 'membership';
            e.target_user_id := NEW.user_id;
            IF TG_TABLE_NAME = 'memberships' THEN
                e.target_type := 'membership';
                e.before_state := CASE WHEN TG_OP = 'UPDATE' THEN OLD.status END;
                e.after_state := NEW.status;
            ELSE
                e.target_type := 'department_assignment';
                e.department_assignment_id := NEW.id;
                e.department_slug := NEW.department_slug;
                IF e.operation = 'department.ended' THEN
                    e.before_state := 'assigned';
                    e.after_state := 'ended';
                    parent_map_key := 'xca.membership_parents';
                    parent_state := 'left';
                ELSE
                    e.after_state := 'assigned';
                END IF;
                UPDATE memberships SET version = version + 1 WHERE user_id = NEW.user_id;
            END IF;
        END IF;
    END IF;
    e.actor_source := CASE WHEN e.actor_id IS NOT NULL THEN 'web' WHEN e.operator IS NOT NULL THEN 'cli' ELSE 'system' END;

    -- A transaction can change multiple accounts; only relate the current target's eligible parent.
    -- 同一事务可能变更多个账户，只关联当前目标满足条件的上游事件。
    IF parent_map_key IS NOT NULL THEN
        parent_map := nullif(current_setting(parent_map_key, true), '')::jsonb;
        SELECT a.id INTO e.upstream_event_id FROM audit_events a
        WHERE a.id = (parent_map ->> e.target_user_id::text)::uuid AND a.correlation_id = e.correlation_id
            AND a.target_user_id = e.target_user_id AND ((parent_map_key = 'xca.account_parents' AND a.operation = 'account.disabled') OR
                (parent_map_key = 'xca.membership_parents' AND a.operation = 'membership.status_changed'
                    AND a.after_state IN ('suspended', 'left') AND (parent_state IS NULL OR a.after_state = parent_state)));
    END IF;
    INSERT INTO audit_events (domain, operation, actor_source, actor_id, operator, reason, target_type, target_user_id,
        department_assignment_id, department_slug, role_assignment_id, role_id, before_state, after_state, correlation_id, upstream_event_id)
    VALUES (e.domain, e.operation, e.actor_source, e.actor_id, e.operator, e.reason, e.target_type, e.target_user_id,
        e.department_assignment_id, e.department_slug, e.role_assignment_id, e.role_id, e.before_state, e.after_state, e.correlation_id, e.upstream_event_id)
    RETURNING id INTO e.id;

    IF e.operation IN ('membership.status_changed', 'account.disabled') THEN
        parent_map_key := CASE WHEN e.domain = 'membership' THEN 'xca.membership_parents' ELSE 'xca.account_parents' END;
        parent_map := coalesce(nullif(current_setting(parent_map_key, true), '')::jsonb, '{}'::jsonb);
        IF e.after_state IN ('suspended', 'left', 'disabled') THEN
            PERFORM set_config(parent_map_key, (parent_map || jsonb_build_object(e.target_user_id::text, e.id))::text, true);
        ELSIF parent_map ? e.target_user_id::text THEN
            PERFORM set_config(parent_map_key, (parent_map - e.target_user_id::text)::text, true);
        END IF;
    END IF;
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION audit_record_change() FROM PUBLIC;

-- PostgreSQL runs same-kind triggers by name: the parent is inserted before rbac_end_membership_assignments.
-- PostgreSQL 按名称顺序执行同类触发器，先写入上游事件，再执行原有的角色撤销联动。
CREATE TRIGGER audit_membership_insert AFTER INSERT ON memberships
    FOR EACH ROW EXECUTE FUNCTION audit_record_change('membership.created');
CREATE TRIGGER audit_membership_status AFTER UPDATE OF status ON memberships
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status) EXECUTE FUNCTION audit_record_change('membership.status_changed');
CREATE TRIGGER audit_department_insert AFTER INSERT ON membership_departments
    FOR EACH ROW EXECUTE FUNCTION audit_record_change('department.assigned');
CREATE TRIGGER audit_department_insert_ended AFTER INSERT ON membership_departments
    FOR EACH ROW WHEN (NEW.ended_at IS NOT NULL) EXECUTE FUNCTION audit_record_change('department.ended');
CREATE TRIGGER audit_department_end AFTER UPDATE OF ended_at ON membership_departments
    FOR EACH ROW WHEN (OLD.ended_at IS NULL AND NEW.ended_at IS NOT NULL) EXECUTE FUNCTION audit_record_change('department.ended');
CREATE TRIGGER audit_role_insert AFTER INSERT ON role_assignments
    FOR EACH ROW EXECUTE FUNCTION audit_record_change('role.granted');
CREATE TRIGGER audit_role_insert_revoked AFTER INSERT ON role_assignments
    FOR EACH ROW WHEN (NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION audit_record_change('role.revoked');
CREATE TRIGGER audit_role_end AFTER UPDATE OF revoked_at ON role_assignments
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION audit_record_change('role.revoked');
CREATE TRIGGER audit_account_disable AFTER UPDATE OF status ON users
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status AND NEW.status = 'disabled') EXECUTE FUNCTION audit_record_change('account.disabled');

COMMIT;
