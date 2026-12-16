BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

CREATE TABLE activity_categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text NOT NULL UNIQUE DEFAULT ('cat_' || replace(gen_random_uuid()::text, '-', ''))
        CHECK (code COLLATE "C" ~ '^[a-z][a-z0-9_]{0,47}$'),
    name_zh text NOT NULL CHECK (
        char_length(name_zh) BETWEEN 1 AND 48 AND name_zh = btrim(name_zh) AND name_zh !~ '[[:cntrl:]]'
    ),
    name_en text NOT NULL CHECK (
        char_length(name_en) BETWEEN 1 AND 48 AND name_en = btrim(name_en) AND name_en !~ '[[:cntrl:]]'
    ),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE UNIQUE INDEX activity_categories_name_zh_unique ON activity_categories (lower(name_zh));
CREATE UNIQUE INDEX activity_categories_name_en_unique ON activity_categories (lower(name_en));

INSERT INTO activity_categories (code, name_zh, name_en) VALUES
    ('tech_talk', '技术分享', 'Tech Talk'),
    ('workshop', '工作坊', 'Workshop'),
    ('competition', '竞赛', 'Competition'),
    ('club_meeting', '学社会议', 'Club Meeting'),
    ('joint_event', '联合活动', 'Joint Event'),
    ('other', '其他活动', 'Other');

-- Convert in place without triggering lifecycle updates or creating synthetic activity revisions.
-- 原列就地转为数组，不触发生命周期变更或产生额外活动版本。
DROP INDEX activities_category_starts;
ALTER TABLE activities DROP CONSTRAINT activities_category_check;
ALTER TABLE activities ALTER COLUMN category TYPE text[] USING ARRAY[category];
ALTER TABLE activities RENAME COLUMN category TO categories;
ALTER TABLE activities ADD CONSTRAINT activities_categories_check CHECK (
    cardinality(categories) BETWEEN 1 AND 12 AND array_ndims(categories) = 1 AND array_lower(categories, 1) = 1
);
CREATE INDEX activities_categories_gin ON activities USING gin (categories);

-- Immutable codes make membership checks stable across concurrent renames.
-- 分类代码不可更改或删除，改名不影响并发写入的活动关联。
CREATE FUNCTION activity_categories_preserve_identity() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'DELETE' OR NEW.id IS DISTINCT FROM OLD.id OR NEW.code IS DISTINCT FROM OLD.code
        OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'activity category identity is immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_categories_preserve_identity BEFORE UPDATE OR DELETE ON activity_categories
    FOR EACH ROW EXECUTE FUNCTION activity_categories_preserve_identity();
CREATE TRIGGER activity_categories_no_truncate BEFORE TRUNCATE ON activity_categories
    FOR EACH STATEMENT EXECUTE FUNCTION audit_reject_change();

CREATE FUNCTION activities_validate_categories() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF (SELECT count(*) FROM activity_categories WHERE code = ANY(NEW.categories)) <> cardinality(NEW.categories) THEN
        RAISE EXCEPTION 'unknown or repeated activity category' USING ERRCODE = '23514', CONSTRAINT = 'activities_categories_check';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activities_validate_categories BEFORE INSERT OR UPDATE OF categories ON activities
    FOR EACH ROW EXECUTE FUNCTION activities_validate_categories();

ALTER TABLE activity_audit_events
    ALTER COLUMN activity_id DROP NOT NULL,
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
        'activity.export.generated', 'activity.category.created', 'activity.category.updated'
    )),
    ADD CONSTRAINT activity_audit_events_target_type_check CHECK (target_type IN (
        'activity', 'organizer', 'registration', 'checkpoint', 'checkin_session', 'attendance', 'projection_token', 'export', 'category'
    )),
    ADD CONSTRAINT activity_audit_events_category_check CHECK (
        (activity_id IS NULL) = (target_type = 'category') AND
        (target_type = 'category') = (operation IN ('activity.category.created', 'activity.category.updated')) AND
        (target_type <> 'category' OR (actor_source = 'web' AND target_id IS NOT NULL))
    );

CREATE FUNCTION activity_categories_audit_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    corr uuid;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.name_zh = NEW.name_zh AND OLD.name_en = NEW.name_en THEN
        RETURN NULL;
    END IF;
    corr := nullif(current_setting('xca.correlation_id', true), '')::uuid;
    IF corr IS NULL THEN
        corr := gen_random_uuid();
        PERFORM set_config('xca.correlation_id', corr::text, true);
    END IF;
    INSERT INTO activity_audit_events (
        correlation_id, operation, actor_source, actor_id, target_type, target_id, before_state, after_state
    ) VALUES (
        corr,
        CASE TG_OP WHEN 'INSERT' THEN 'activity.category.created' ELSE 'activity.category.updated' END,
        'web', nullif(current_setting('xca.actor_id', true), '')::uuid, 'category', NEW.id,
        CASE WHEN TG_OP = 'UPDATE' THEN jsonb_build_array(OLD.name_zh, OLD.name_en)::text END,
        jsonb_build_array(NEW.name_zh, NEW.name_en)::text
    );
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION activity_categories_audit_change(), activity_categories_preserve_identity(),
    activities_validate_categories() FROM PUBLIC;
CREATE TRIGGER activity_categories_audit_change AFTER INSERT OR UPDATE ON activity_categories
    FOR EACH ROW EXECUTE FUNCTION activity_categories_audit_change();

-- Restrict inherited table grants without granting new access to readers.
-- 收窄默认表权限，不为只读角色增加写入能力。
REVOKE ALL ON activity_categories FROM PUBLIC;
DO $$
DECLARE
    principal record;
BEGIN
    FOR principal IN SELECT r.rolname, bool_or(a.privilege_type = 'SELECT') AS can_read,
        bool_or(a.privilege_type = 'INSERT') AS can_insert, bool_or(a.privilege_type = 'UPDATE') AS can_update
        FROM pg_class c, LATERAL aclexplode(c.relacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE c.oid = 'activity_categories'::regclass AND a.grantee <> c.relowner GROUP BY r.rolname
    LOOP
        EXECUTE format('REVOKE ALL ON activity_categories FROM %I', principal.rolname);
        IF principal.can_read THEN
            EXECUTE format('GRANT SELECT ON activity_categories TO %I', principal.rolname);
        END IF;
        IF principal.can_insert THEN
            EXECUTE format('GRANT INSERT (name_zh, name_en) ON activity_categories TO %I', principal.rolname);
        END IF;
        IF principal.can_update THEN
            EXECUTE format('GRANT UPDATE (name_zh, name_en) ON activity_categories TO %I', principal.rolname);
        END IF;
    END LOOP;
    FOR principal IN SELECT f.proname, r.rolname FROM pg_proc f,
        LATERAL aclexplode(f.proacl) a JOIN pg_roles r ON r.oid = a.grantee
        WHERE f.oid IN ('activity_categories_audit_change()'::regprocedure, 'activity_categories_preserve_identity()'::regprocedure,
            'activities_validate_categories()'::regprocedure) AND a.grantee <> f.proowner
    LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %I() FROM %I', principal.proname, principal.rolname);
    END LOOP;
END;
$$;

COMMIT;
