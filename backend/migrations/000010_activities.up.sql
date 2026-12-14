BEGIN;

-- Pin trigger lookups to the migration schema, ahead of caller-owned temporary objects.
-- 触发器只在迁移指定的模式内查找业务对象，不优先使用调用方持有的临时对象。
SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Extend global RBAC with the activity_admin role and atomic activity permissions.
-- 在现有全局 RBAC 中新增 activity_admin 角色与原子活动权限。
ALTER TABLE roles DROP CONSTRAINT roles_check;
ALTER TABLE roles ADD CONSTRAINT roles_check CHECK (
    (id = 'access_admin' AND NOT requires_active_member AND NOT web_delegable) OR
    (id = 'membership_admin' AND requires_active_member AND web_delegable) OR
    (id = 'activity_admin' AND requires_active_member AND web_delegable)
);
INSERT INTO roles VALUES ('activity_admin', true, true);

ALTER TABLE permissions DROP CONSTRAINT permissions_id_check;
ALTER TABLE permissions ADD CONSTRAINT permissions_id_check CHECK (id IN (
    'membership.read', 'membership.status.manage', 'department.assignment.manage', 'audit.membership.read',
    'invitation.read', 'invitation.create', 'invitation.revoke',
    'rbac.catalog.read', 'rbac.assignment.read', 'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read',
    'activity.manage', 'activity.publish', 'activity.registration.manage',
    'activity.attendance.manage', 'activity.audit.read'
));
ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_check CHECK (
    (role_id = 'membership_admin' AND permission_id IN ('membership.read', 'membership.status.manage',
        'department.assignment.manage', 'audit.membership.read', 'invitation.read', 'invitation.create', 'invitation.revoke')) OR
    (role_id = 'access_admin' AND permission_id IN ('rbac.catalog.read', 'rbac.assignment.read',
        'rbac.assignment.grant', 'rbac.assignment.revoke', 'audit.rbac.read')) OR
    (role_id = 'activity_admin' AND permission_id IN ('activity.manage', 'activity.publish',
        'activity.registration.manage', 'activity.attendance.manage', 'activity.audit.read'))
);
INSERT INTO permissions VALUES
    ('activity.manage'), ('activity.publish'), ('activity.registration.manage'),
    ('activity.attendance.manage'), ('activity.audit.read');
INSERT INTO role_permissions VALUES
    ('activity_admin', 'activity.manage'),
    ('activity_admin', 'activity.publish'),
    ('activity_admin', 'activity.registration.manage'),
    ('activity_admin', 'activity.attendance.manage'),
    ('activity_admin', 'activity.audit.read');

-- Replace the web delegation checks on role_assignments so access_admin can delegate activity_admin as well.
-- 替换 role_assignments 的 Web 委派约束，使权限管理员也能委派活动管理员。
DO $$
DECLARE c name;
BEGIN
    FOR c IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'role_assignments'::regclass AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%membership_admin%'
    LOOP
        EXECUTE format('ALTER TABLE role_assignments DROP CONSTRAINT %I', c);
    END LOOP;
END;
$$;
ALTER TABLE role_assignments ADD CONSTRAINT role_assignments_web_grant_check CHECK (
    grant_source <> 'web' OR (role_id IN ('membership_admin', 'activity_admin') AND granted_by <> user_id)
);
ALTER TABLE role_assignments ADD CONSTRAINT role_assignments_web_revoke_check CHECK (
    revoke_source IS DISTINCT FROM 'web' OR (role_id IN ('membership_admin', 'activity_admin') AND revoked_by <> user_id)
);

-- Allow role audit events to record activity_admin grants and revocations.
-- 允许权限审计事件记录 activity_admin 角色的授予与撤销。
ALTER TABLE audit_events DROP CONSTRAINT audit_events_operation_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_operation_check CHECK ((CASE target_type
    WHEN 'invitation' THEN
        (operation = 'invitation.created' AND before_state IS NULL AND after_state = 'active') OR
        (operation = 'invitation.revoked' AND before_state = 'active' AND after_state = 'revoked') OR
        (operation = 'invitation.used' AND before_state = 'active' AND after_state = 'used'
            AND actor_source = 'web' AND actor_id = target_user_id)
    WHEN 'membership' THEN after_state IN ('pending', 'active', 'suspended', 'left') AND
        ((operation = 'membership.created' AND before_state IS NULL) OR
         (operation = 'membership.status_changed' AND before_state IN ('pending', 'active', 'suspended', 'left')
            AND before_state <> after_state))
    WHEN 'department_assignment' THEN
        (operation = 'department.assigned' AND before_state IS NULL AND after_state = 'assigned') OR
        (operation = 'department.ended' AND before_state = 'assigned' AND after_state = 'ended')
    WHEN 'role_assignment' THEN role_id IN ('membership_admin', 'access_admin', 'activity_admin') AND reason IS NOT NULL AND (
        (operation = 'role.granted' AND actor_source IN ('web', 'cli') AND before_state IS NULL AND after_state = 'granted') OR
        (operation IN ('role.bootstrap', 'role.recover') AND role_id = 'access_admin' AND actor_source = 'cli'
            AND before_state IS NULL AND after_state = 'granted') OR
        (operation = 'role.revoked' AND before_state = 'granted' AND after_state = 'revoked'))
    WHEN 'account' THEN operation = 'account.disabled' AND before_state = 'active' AND after_state = 'disabled'
    ELSE false END) IS TRUE);

-- Extend bound step-up purposes for high-risk activity management and Passkey-enhanced Pulse check-in.
-- 扩展目标绑定二次认证用途，覆盖高风险活动管理操作与 Passkey 增强签到。
ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent;
ALTER TABLE passkey_step_up ADD CONSTRAINT passkey_step_up_intent CHECK (
    (purpose IN ('oidc_reauth', 'activity_checkin') AND NOT verified_by_otp AND operation_target IS NOT NULL
        AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$') OR
    (purpose IN ('register', 'revoke') AND operation_target IS NULL AND NOT verified_by_otp) OR
    (purpose IN ('rbac_grant', 'rbac_revoke', 'membership_status', 'invitation_create', 'invitation_revoke',
        'activity_cancel', 'activity_archive', 'activity_organizer', 'activity_attendance_override')
        AND operation_target IS NOT NULL AND operation_target COLLATE "C" ~ '^[0-9a-f]{64}$'
        AND (NOT verified_by_otp OR credential_id IS NULL))
);

CREATE TABLE activities (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug text NOT NULL UNIQUE CHECK (
        char_length(slug) BETWEEN 3 AND 80 AND slug COLLATE "C" ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$'
    ),
    title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 160 AND title !~ '[[:cntrl:]]'),
    summary text NOT NULL DEFAULT '' CHECK (char_length(summary) <= 400 AND summary !~ E'[\\x00-\\x08\\x0b\\x0c\\x0e-\\x1f\\x7f]'),
    description_md text NOT NULL DEFAULT '' CHECK (char_length(description_md) <= 32000 AND description_md !~ E'[\\x00-\\x08\\x0b\\x0c\\x0e-\\x1f\\x7f]'),
    cover_url text CHECK (
        cover_url IS NULL OR (
            char_length(cover_url) <= 500 AND cover_url !~ '[[:space:][:cntrl:]]'
            AND (cover_url COLLATE "C" ~ '^https://[^/]+(/.*)?$' OR cover_url COLLATE "C" ~ '^/(activities|brand)/[A-Za-z0-9._/-]+$')
        )
    ),
    category text NOT NULL CHECK (category IN ('tech_talk', 'workshop', 'competition', 'club_meeting', 'joint_event', 'other')),
    department_slug text REFERENCES departments(slug),
    organizer_label text NOT NULL DEFAULT '' CHECK (char_length(organizer_label) <= 120 AND organizer_label !~ '[[:cntrl:]]'),
    speakers jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(speakers) = 'array'),
    format text NOT NULL DEFAULT 'offline' CHECK (format IN ('offline', 'online', 'hybrid')),
    location text NOT NULL DEFAULT '' CHECK (char_length(location) <= 240 AND location !~ '[[:cntrl:]]'),
    online_url text CHECK (
        online_url IS NULL OR (
            char_length(online_url) <= 500 AND online_url !~ '[[:space:][:cntrl:]]'
            AND online_url COLLATE "C" ~ '^https://[^/]+(/.*)?$'
        )
    ),
    online_access_policy text NOT NULL DEFAULT 'registered' CHECK (online_access_policy IN ('public', 'authenticated', 'registered')),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    registration_opens_at timestamptz,
    registration_closes_at timestamptz,
    CHECK (registration_opens_at IS NULL OR registration_closes_at IS NULL OR registration_closes_at > registration_opens_at),
    visibility text NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'authenticated', 'member')),
    eligibility text NOT NULL DEFAULT 'active_member' CHECK (eligibility IN ('authenticated', 'active_member')),
    featured boolean NOT NULL DEFAULT false,
    capacity integer CHECK (capacity IS NULL OR (capacity BETWEEN 1 AND 10000)),
    waitlist_enabled boolean NOT NULL DEFAULT false,
    agenda jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(agenda) = 'array'),
    resources jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(resources) = 'array'),
    recap_md text NOT NULL DEFAULT '' CHECK (char_length(recap_md) <= 32000 AND recap_md !~ E'[\\x00-\\x08\\x0b\\x0c\\x0e-\\x1f\\x7f]'),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'completed', 'cancelled', 'archived')),
    version bigint NOT NULL DEFAULT 1 CONSTRAINT activities_version_check CHECK (version BETWEEN 1 AND 9007199254740991),
    created_by uuid NOT NULL REFERENCES users(id),
    updated_by uuid NOT NULL REFERENCES users(id),
    published_at timestamptz,
    cancelled_at timestamptz,
    completed_at timestamptz,
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX activities_status_starts ON activities(status, starts_at DESC, id DESC);
CREATE INDEX activities_category_starts ON activities(category, starts_at DESC, id DESC);
CREATE INDEX activities_featured_starts ON activities(starts_at DESC, id DESC) WHERE featured AND status IN ('published', 'completed');

-- Enforce the activity lifecycle state machine and optimistic version increments at the database layer.
-- 在数据库层强制校验活动生命周期状态机与乐观版本递增。
CREATE FUNCTION activities_enforce_lifecycle() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'draft' THEN
            RAISE EXCEPTION 'new activities must start in draft status' USING ERRCODE = 'check_violation';
        END IF;
        NEW.version := 1;
        NEW.created_at := clock_timestamp();
        NEW.updated_at := NEW.created_at;
        NEW.published_at := NULL;
        NEW.cancelled_at := NULL;
        NEW.completed_at := NULL;
        NEW.archived_at := NULL;
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'activity identity metadata is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.status IS DISTINCT FROM OLD.status THEN
        IF NOT (
            (OLD.status = 'draft' AND NEW.status = 'published') OR
            (OLD.status = 'published' AND NEW.status IN ('completed', 'cancelled')) OR
            (OLD.status IN ('completed', 'cancelled') AND NEW.status = 'archived')
        ) THEN
            RAISE EXCEPTION 'invalid activity lifecycle transition from % to %', OLD.status, NEW.status USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.status = 'published' THEN
            NEW.published_at := clock_timestamp();
        ELSIF NEW.status = 'completed' THEN
            NEW.completed_at := clock_timestamp();
        ELSIF NEW.status = 'cancelled' THEN
            NEW.cancelled_at := clock_timestamp();
        ELSIF NEW.status = 'archived' THEN
            NEW.archived_at := clock_timestamp();
        END IF;
    ELSIF OLD.status = 'archived' THEN
        RAISE EXCEPTION 'archived activities cannot be modified' USING ERRCODE = 'check_violation';
    END IF;
    NEW.version := OLD.version + 1;
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END;
$$;
CREATE TRIGGER activities_enforce_lifecycle BEFORE INSERT OR UPDATE ON activities
    FOR EACH ROW EXECUTE FUNCTION activities_enforce_lifecycle();

CREATE FUNCTION activities_preserve_records() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'activity records cannot be deleted' USING ERRCODE = 'check_violation';
END;
$$;
CREATE TRIGGER activities_preserve_records BEFORE DELETE ON activities
    FOR EACH ROW EXECUTE FUNCTION activities_preserve_records();

CREATE TABLE activity_organizers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    user_id uuid NOT NULL REFERENCES users(id),
    assigned_by uuid NOT NULL REFERENCES users(id),
    assigned_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_by uuid REFERENCES users(id),
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= assigned_at),
    revoke_source text CHECK (revoke_source IN ('web', 'membership_lifecycle', 'account_lifecycle')),
    revoke_reason text CHECK (revoke_reason IS NULL OR (char_length(btrim(revoke_reason)) BETWEEN 1 AND 240 AND revoke_reason !~ '[[:cntrl:]]')),
    CHECK (
        (revoked_at IS NULL AND revoked_by IS NULL AND revoke_source IS NULL AND revoke_reason IS NULL) OR
        (revoked_at IS NOT NULL AND revoke_source IS NOT NULL AND revoke_reason IS NOT NULL AND ((revoke_source = 'web') = (revoked_by IS NOT NULL)))
    )
);
CREATE UNIQUE INDEX activity_organizers_active ON activity_organizers (activity_id, user_id) WHERE revoked_at IS NULL;
CREATE INDEX activity_organizers_user ON activity_organizers (user_id, activity_id) WHERE revoked_at IS NULL;

CREATE FUNCTION activity_organizer_preserve_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'activity organizer history cannot be deleted' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.revoked_at IS NOT NULL OR NEW.activity_id IS DISTINCT FROM OLD.activity_id OR
       NEW.user_id IS DISTINCT FROM OLD.user_id OR NEW.assigned_by IS DISTINCT FROM OLD.assigned_by OR
       NEW.assigned_at IS DISTINCT FROM OLD.assigned_at THEN
        RAISE EXCEPTION 'activity organizer history cannot be rewritten' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_organizer_preserve_history BEFORE UPDATE OR DELETE ON activity_organizers
    FOR EACH ROW EXECUTE FUNCTION activity_organizer_preserve_history();

-- Revoke member-dependent roles and activity organizer assignments when membership ends or suspends.
-- 成员暂停或退出时，同步撤销依赖成员资格的全局角色与活动负责人关系。
CREATE OR REPLACE FUNCTION rbac_end_membership_assignments() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.status IN ('suspended', 'left') AND NEW.status IS DISTINCT FROM OLD.status THEN
        UPDATE role_assignments SET revoked_at = clock_timestamp(),
            revoke_source = 'membership_lifecycle', revoke_reason = 'membership ' || NEW.status
        WHERE user_id = NEW.user_id AND role_id IN ('membership_admin', 'activity_admin') AND revoked_at IS NULL;
        UPDATE activity_organizers SET revoked_at = clock_timestamp(),
            revoke_source = 'membership_lifecycle', revoke_reason = 'membership ' || NEW.status
        WHERE user_id = NEW.user_id AND revoked_at IS NULL;
        UPDATE activity_projection_tokens SET revoked_at = clock_timestamp(),
            revoked_by = NULL, revoke_source = 'issuer_lifecycle'
        WHERE created_by = NEW.user_id AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION activity_end_account_organizers() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.status = 'disabled' AND OLD.status IS DISTINCT FROM NEW.status THEN
        UPDATE activity_organizers SET revoked_at = clock_timestamp(),
            revoke_source = 'account_lifecycle', revoke_reason = 'account disabled'
        WHERE user_id = NEW.id AND revoked_at IS NULL;
        UPDATE activity_projection_tokens SET revoked_at = clock_timestamp(),
            revoked_by = NULL, revoke_source = 'issuer_lifecycle'
        WHERE created_by = NEW.id AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_end_account_organizers AFTER UPDATE OF status ON users
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status AND NEW.status = 'disabled')
    EXECUTE FUNCTION activity_end_account_organizers();

CREATE SEQUENCE activity_registration_waitlist_seq;

CREATE TABLE activity_registrations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    user_id uuid NOT NULL REFERENCES users(id),
    status text NOT NULL CHECK (status IN ('registered', 'waitlisted', 'cancelled', 'rejected')),
    waitlist_seq bigint CHECK ((status = 'waitlisted') = (waitlist_seq IS NOT NULL)),
    registered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    promoted_at timestamptz,
    cancelled_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_by uuid REFERENCES users(id),
    note text CHECK (note IS NULL OR (char_length(btrim(note)) BETWEEN 1 AND 240 AND note !~ '[[:cntrl:]]')),
    UNIQUE (activity_id, user_id),
    UNIQUE (id, activity_id, user_id)
);
CREATE INDEX activity_registrations_activity_status ON activity_registrations (activity_id, status, registered_at ASC, id ASC);
CREATE INDEX activity_registrations_waitlist ON activity_registrations (activity_id, waitlist_seq ASC, id ASC) WHERE status = 'waitlisted';
CREATE INDEX activity_registrations_user ON activity_registrations (user_id, registered_at DESC, id DESC);

CREATE TABLE activity_checkpoints (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    kind text NOT NULL CHECK (kind IN ('check_in', 'checkpoint', 'check_out')),
    title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 120 AND title !~ '[[:cntrl:]]'),
    sort_order integer NOT NULL DEFAULT 0 CHECK (sort_order BETWEEN 0 AND 1000),
    required_for_completion boolean NOT NULL DEFAULT true,
    allow_qr boolean NOT NULL DEFAULT true,
    allow_code boolean NOT NULL DEFAULT true,
    CHECK (allow_qr OR allow_code),
    require_passkey boolean NOT NULL DEFAULT false,
    require_registration boolean NOT NULL DEFAULT true,
    rotation_seconds integer NOT NULL DEFAULT 30 CHECK (rotation_seconds BETWEEN 15 AND 120),
    grace_seconds integer NOT NULL DEFAULT 15 CHECK (grace_seconds BETWEEN 0 AND 30),
    opens_at timestamptz,
    closes_at timestamptz,
    CHECK (opens_at IS NULL OR closes_at IS NULL OR closes_at > opens_at),
    late_after timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, activity_id)
);
CREATE INDEX activity_checkpoints_activity_order ON activity_checkpoints (activity_id, sort_order ASC, created_at ASC, id ASC);

CREATE TABLE activity_checkin_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    checkpoint_id uuid NOT NULL,
    status text NOT NULL CHECK (status IN ('open', 'paused', 'closed')),
    epoch_salt bytea NOT NULL CHECK (octet_length(epoch_salt) = 32),
    resume_generation integer NOT NULL DEFAULT 1 CHECK (resume_generation >= 1),
    resumed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    rotation_seconds integer NOT NULL CHECK (rotation_seconds BETWEEN 15 AND 120),
    grace_seconds integer NOT NULL CHECK (grace_seconds BETWEEN 0 AND 30),
    opened_by uuid NOT NULL REFERENCES users(id),
    opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    paused_at timestamptz,
    closed_by uuid REFERENCES users(id),
    closed_at timestamptz CHECK (closed_at IS NULL OR closed_at >= opened_at),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (checkpoint_id, activity_id) REFERENCES activity_checkpoints(id, activity_id),
    UNIQUE (id, activity_id, checkpoint_id)
);
CREATE UNIQUE INDEX activity_checkin_sessions_live ON activity_checkin_sessions (checkpoint_id) WHERE status IN ('open', 'paused');
CREATE INDEX activity_checkin_sessions_activity ON activity_checkin_sessions (activity_id, opened_at DESC, id DESC);

CREATE TABLE activity_checkin_challenges (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL,
    activity_id uuid NOT NULL,
    checkpoint_id uuid NOT NULL,
    resume_generation integer NOT NULL CHECK (resume_generation >= 1),
    sequence_no bigint NOT NULL CHECK (sequence_no >= 1),
    qr_token_digest bytea NOT NULL UNIQUE CHECK (octet_length(qr_token_digest) = 32),
    code_hmac bytea NOT NULL CHECK (octet_length(code_hmac) = 32),
    issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL CHECK (expires_at > issued_at),
    grace_until timestamptz NOT NULL CHECK (grace_until >= expires_at),
    revoked_at timestamptz,
    FOREIGN KEY (session_id, activity_id, checkpoint_id) REFERENCES activity_checkin_sessions(id, activity_id, checkpoint_id),
    UNIQUE (session_id, resume_generation, sequence_no),
    UNIQUE (id, activity_id, checkpoint_id)
);
CREATE INDEX activity_checkin_challenges_code ON activity_checkin_challenges (activity_id, checkpoint_id, code_hmac) WHERE revoked_at IS NULL;
CREATE INDEX activity_checkin_challenges_active ON activity_checkin_challenges (session_id, grace_until DESC) WHERE revoked_at IS NULL;

CREATE TABLE activity_attendance (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    checkpoint_id uuid NOT NULL,
    user_id uuid NOT NULL REFERENCES users(id),
    registration_id uuid,
    status text NOT NULL DEFAULT 'valid' CHECK (status IN ('valid', 'revoked')),
    verification_method text NOT NULL CHECK (verification_method IN ('qr', 'code', 'qr_passkey', 'code_passkey', 'manual')),
    is_late boolean NOT NULL DEFAULT false,
    checked_in_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    challenge_id uuid,
    session_id uuid,
    recorded_by uuid NOT NULL REFERENCES users(id),
    override_reason text CHECK (override_reason IS NULL OR (char_length(btrim(override_reason)) BETWEEN 1 AND 240 AND override_reason !~ '[[:cntrl:]]')),
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= checked_in_at),
    revoked_by uuid REFERENCES users(id),
    revoke_reason text CHECK (revoke_reason IS NULL OR (char_length(btrim(revoke_reason)) BETWEEN 1 AND 240 AND revoke_reason !~ '[[:cntrl:]]')),
    supersedes_id uuid REFERENCES activity_attendance(id),
    FOREIGN KEY (checkpoint_id, activity_id) REFERENCES activity_checkpoints(id, activity_id),
    FOREIGN KEY (registration_id, activity_id, user_id) REFERENCES activity_registrations(id, activity_id, user_id),
    FOREIGN KEY (challenge_id, activity_id, checkpoint_id) REFERENCES activity_checkin_challenges(id, activity_id, checkpoint_id),
    FOREIGN KEY (session_id, activity_id, checkpoint_id) REFERENCES activity_checkin_sessions(id, activity_id, checkpoint_id),
    CHECK ((verification_method = 'manual') = (challenge_id IS NULL)),
    CHECK (verification_method <> 'manual' OR override_reason IS NOT NULL),
    CHECK (
        (status = 'valid' AND revoked_at IS NULL AND revoked_by IS NULL AND revoke_reason IS NULL) OR
        (status = 'revoked' AND revoked_at IS NOT NULL AND revoked_by IS NOT NULL AND revoke_reason IS NOT NULL)
    )
);
CREATE UNIQUE INDEX activity_attendance_valid ON activity_attendance (checkpoint_id, user_id) WHERE status = 'valid';
CREATE INDEX activity_attendance_activity_time ON activity_attendance (activity_id, checked_in_at DESC, id DESC);
CREATE INDEX activity_attendance_user_time ON activity_attendance (user_id, checked_in_at DESC, id DESC);

CREATE FUNCTION activity_attendance_preserve_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'activity attendance history cannot be deleted' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.status = 'revoked' OR
       (NEW.id, NEW.activity_id, NEW.checkpoint_id, NEW.user_id, NEW.registration_id,
        NEW.verification_method, NEW.is_late, NEW.checked_in_at, NEW.challenge_id,
        NEW.session_id, NEW.recorded_by, NEW.override_reason, NEW.supersedes_id)
       IS DISTINCT FROM
       (OLD.id, OLD.activity_id, OLD.checkpoint_id, OLD.user_id, OLD.registration_id,
        OLD.verification_method, OLD.is_late, OLD.checked_in_at, OLD.challenge_id,
        OLD.session_id, OLD.recorded_by, OLD.override_reason, OLD.supersedes_id) THEN
        RAISE EXCEPTION 'activity attendance facts cannot be rewritten' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_attendance_preserve_history BEFORE UPDATE OR DELETE ON activity_attendance
    FOR EACH ROW EXECUTE FUNCTION activity_attendance_preserve_history();

CREATE TABLE activity_projection_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT (clock_timestamp() + interval '8 hours') CHECK (expires_at > created_at),
    revoked_by uuid REFERENCES users(id),
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= created_at),
    revoke_source text CHECK (revoke_source IN ('web', 'rotation', 'activity_lifecycle', 'issuer_lifecycle')),
    CHECK (
        (revoked_at IS NULL AND revoked_by IS NULL AND revoke_source IS NULL) OR
        (revoked_at IS NOT NULL AND revoke_source IS NOT NULL AND ((revoke_source IN ('web', 'rotation')) = (revoked_by IS NOT NULL)))
    )
);
CREATE UNIQUE INDEX activity_projection_tokens_active ON activity_projection_tokens (activity_id) WHERE revoked_at IS NULL;

CREATE FUNCTION activity_projection_tokens_preserve_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'activity projection token history cannot be deleted' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.revoked_at IS NOT NULL OR
       (NEW.id, NEW.activity_id, NEW.token_digest, NEW.created_by, NEW.created_at, NEW.expires_at)
       IS DISTINCT FROM
       (OLD.id, OLD.activity_id, OLD.token_digest, OLD.created_by, OLD.created_at, OLD.expires_at) THEN
        RAISE EXCEPTION 'activity projection token history cannot be rewritten or reactivated' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_projection_tokens_preserve_history BEFORE UPDATE OR DELETE ON activity_projection_tokens
    FOR EACH ROW EXECUTE FUNCTION activity_projection_tokens_preserve_history();

CREATE FUNCTION activity_revoke_tokens_on_lifecycle() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.status IN ('completed', 'cancelled', 'archived') AND NEW.status IS DISTINCT FROM OLD.status THEN
        UPDATE activity_projection_tokens SET revoked_at = clock_timestamp(),
            revoked_by = NULL, revoke_source = 'activity_lifecycle'
        WHERE activity_id = NEW.id AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_revoke_tokens_on_lifecycle AFTER UPDATE OF status ON activities
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status AND NEW.status IN ('completed', 'cancelled', 'archived'))
    EXECUTE FUNCTION activity_revoke_tokens_on_lifecycle();

CREATE FUNCTION activity_revoke_tokens_on_organizer_revoke() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL THEN
        UPDATE activity_projection_tokens p SET revoked_at = clock_timestamp(),
            revoked_by = NULL, revoke_source = 'issuer_lifecycle'
        WHERE p.activity_id = NEW.activity_id AND p.created_by = NEW.user_id AND p.revoked_at IS NULL
          AND NOT EXISTS (
              SELECT 1 FROM role_assignments a
              JOIN users u ON u.id = a.user_id
              JOIN memberships m ON m.user_id = a.user_id AND m.status = 'active'
              WHERE a.user_id = NEW.user_id AND a.role_id = 'activity_admin'
                AND a.scope = 'global' AND a.revoked_at IS NULL AND u.status = 'active'
          );
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_revoke_tokens_on_organizer_revoke AFTER UPDATE OF revoked_at ON activity_organizers
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION activity_revoke_tokens_on_organizer_revoke();

CREATE FUNCTION activity_revoke_tokens_on_role_revoke() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL AND NEW.role_id = 'activity_admin' THEN
        UPDATE activity_projection_tokens p SET revoked_at = clock_timestamp(),
            revoked_by = NULL, revoke_source = 'issuer_lifecycle'
        WHERE p.created_by = NEW.user_id AND p.revoked_at IS NULL
          AND NOT EXISTS (
              SELECT 1 FROM activity_organizers o
              JOIN users u ON u.id = o.user_id
              JOIN memberships m ON m.user_id = o.user_id AND m.status = 'active'
              WHERE o.activity_id = p.activity_id AND o.user_id = NEW.user_id
                AND o.revoked_at IS NULL AND u.status = 'active'
          );
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER activity_revoke_tokens_on_role_revoke AFTER UPDATE OF revoked_at ON role_assignments
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL AND NEW.role_id = 'activity_admin')
    EXECUTE FUNCTION activity_revoke_tokens_on_role_revoke();

CREATE TABLE activity_exports (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id uuid NOT NULL REFERENCES activities(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    kind text NOT NULL CHECK (kind IN ('registrations', 'attendance', 'summary')),
    row_count integer NOT NULL CHECK (row_count >= 0),
    exported_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX activity_exports_activity ON activity_exports (activity_id, exported_at DESC, id DESC);

-- Independent append-only audit domain for all activity, organizer, registration, Pulse, attendance, and export operations.
-- 独立的只追加活动审计域，记录活动、负责人、报名调整、签到会话、补签撤销及导出事件。
CREATE TABLE activity_audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    correlation_id uuid NOT NULL,
    operation text NOT NULL CHECK (operation IN (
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
    actor_source text NOT NULL CHECK (actor_source IN ('web', 'system')),
    actor_id uuid REFERENCES users(id),
    activity_id uuid NOT NULL REFERENCES activities(id),
    target_type text NOT NULL CHECK (target_type IN (
        'activity', 'organizer', 'registration', 'checkpoint', 'checkin_session', 'attendance', 'projection_token', 'export'
    )),
    target_id uuid,
    target_user_id uuid REFERENCES users(id),
    before_state text,
    after_state text NOT NULL,
    reason text CHECK (reason IS NULL OR (char_length(btrim(reason)) BETWEEN 1 AND 240 AND reason !~ '[[:cntrl:]]')),
    CONSTRAINT activity_audit_events_actor_check CHECK (
        (actor_source = 'web' AND actor_id IS NOT NULL) OR
        (actor_source = 'system' AND actor_id IS NULL)
    ),
    CONSTRAINT activity_audit_events_safe_text CHECK (
        coalesce(reason, '') COLLATE "C" !~*
        '@|[a-z0-9_-]{43}|[0-9]{6}|(cookie|authorization)\s*:|(xca_session(_dev)?|step_up_id|token|otp|password)\s*[:=]'
    )
);
CREATE INDEX activity_audit_events_time ON activity_audit_events (occurred_at DESC, id DESC);
CREATE INDEX activity_audit_events_activity_time ON activity_audit_events (activity_id, occurred_at DESC, id DESC);
CREATE INDEX activity_audit_events_operation_time ON activity_audit_events (operation, occurred_at DESC, id DESC);
CREATE INDEX activity_audit_events_target_user ON activity_audit_events (target_user_id, occurred_at DESC, id DESC) WHERE target_user_id IS NOT NULL;

CREATE TRIGGER activity_audit_events_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON activity_audit_events
    FOR EACH STATEMENT EXECUTE FUNCTION audit_reject_change();
ALTER TABLE activity_audit_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY activity_audit_events_read ON activity_audit_events FOR SELECT USING (true);

REVOKE ALL ON activity_audit_events FROM PUBLIC;
DO $$
DECLARE reader name;
BEGIN
    FOR reader IN SELECT DISTINCT r.rolname FROM pg_class c, LATERAL aclexplode(c.relacl) a
        JOIN pg_roles r ON r.oid = a.grantee WHERE c.oid = 'activity_audit_events'::regclass AND a.grantee <> c.relowner
    LOOP
        EXECUTE format('REVOKE INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER ON activity_audit_events FROM %I', reader);
    END LOOP;
END;
$$;

CREATE FUNCTION activity_audit_record_change() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    corr uuid;
    actor uuid;
    reason_val text;
    source_val text;
    op text;
    ttype text;
    act_id uuid;
    tid uuid;
    tuser uuid;
    bstate text;
    astate text;
BEGIN
    corr := nullif(current_setting('xca.correlation_id', true), '')::uuid;
    IF corr IS NULL THEN
        corr := gen_random_uuid();
        PERFORM set_config('xca.correlation_id', corr::text, true);
    END IF;
    actor := nullif(current_setting('xca.actor_id', true), '')::uuid;
    reason_val := nullif(current_setting('xca.reason', true), '');

    IF TG_TABLE_NAME = 'activities' THEN
        ttype := 'activity';
        act_id := NEW.id;
        tid := NEW.id;
        IF actor IS NULL THEN
            actor := NEW.updated_by;
        END IF;
        source_val := 'web';
        IF TG_OP = 'INSERT' THEN
            op := 'activity.created';
            astate := NEW.status;
        ELSIF NEW.status IS DISTINCT FROM OLD.status THEN
            op := 'activity.' || NEW.status;
            bstate := OLD.status;
            astate := NEW.status;
        ELSE
            op := 'activity.updated';
            bstate := 'v' || OLD.version::text;
            astate := 'v' || NEW.version::text;
        END IF;
    ELSIF TG_TABLE_NAME = 'activity_organizers' THEN
        ttype := 'organizer';
        act_id := NEW.activity_id;
        tid := NEW.id;
        tuser := NEW.user_id;
        IF TG_OP = 'INSERT' THEN
            op := 'activity.organizer.added';
            actor := NEW.assigned_by;
            source_val := 'web';
            astate := 'active';
        ELSE
            op := 'activity.organizer.revoked';
            bstate := 'active';
            astate := 'revoked';
            reason_val := NEW.revoke_reason;
            IF NEW.revoke_source = 'web' THEN
                actor := NEW.revoked_by;
                source_val := 'web';
            ELSE
                actor := NULL;
                source_val := 'system';
            END IF;
        END IF;
    ELSIF TG_TABLE_NAME = 'activity_registrations' THEN
        IF nullif(current_setting('xca.activity_admin_registration', true), '') IS DISTINCT FROM '1' THEN
            RETURN NULL;
        END IF;
        ttype := 'registration';
        act_id := NEW.activity_id;
        tid := NEW.id;
        tuser := NEW.user_id;
        op := 'activity.registration.adjusted';
        actor := COALESCE(actor, NEW.updated_by);
        source_val := 'web';
        IF TG_OP = 'UPDATE' THEN
            bstate := OLD.status;
        END IF;
        astate := NEW.status;
        reason_val := COALESCE(reason_val, NEW.note);
    ELSIF TG_TABLE_NAME = 'activity_checkpoints' THEN
        ttype := 'checkpoint';
        act_id := NEW.activity_id;
        tid := NEW.id;
        IF actor IS NULL THEN
            SELECT updated_by INTO actor FROM activities WHERE id = NEW.activity_id;
        END IF;
        source_val := 'web';
        IF TG_OP = 'INSERT' THEN
            op := 'activity.checkpoint.created';
            astate := NEW.kind;
        ELSE
            op := 'activity.checkpoint.updated';
            bstate := OLD.kind;
            astate := NEW.kind;
        END IF;
    ELSIF TG_TABLE_NAME = 'activity_checkin_sessions' THEN
        ttype := 'checkin_session';
        act_id := NEW.activity_id;
        tid := NEW.id;
        source_val := 'web';
        IF TG_OP = 'INSERT' THEN
            op := 'activity.pulse.opened';
            actor := COALESCE(actor, NEW.opened_by);
            astate := NEW.status;
        ELSE
            bstate := OLD.status;
            astate := NEW.status;
            IF NEW.status = 'paused' THEN
                op := 'activity.pulse.paused';
            ELSIF NEW.status = 'open' THEN
                op := 'activity.pulse.resumed';
            ELSE
                op := 'activity.pulse.closed';
                actor := COALESCE(actor, NEW.closed_by);
            END IF;
        END IF;
    ELSIF TG_TABLE_NAME = 'activity_attendance' THEN
        ttype := 'attendance';
        act_id := NEW.activity_id;
        tid := NEW.id;
        tuser := NEW.user_id;
        source_val := 'web';
        IF TG_OP = 'INSERT' THEN
            IF NEW.verification_method <> 'manual' THEN
                RETURN NULL;
            END IF;
            actor := NEW.recorded_by;
            reason_val := NEW.override_reason;
            IF NEW.supersedes_id IS NOT NULL THEN
                op := 'activity.attendance.corrected';
                bstate := 'revoked';
            ELSE
                op := 'activity.attendance.manual_recorded';
            END IF;
            astate := 'manual';
        ELSE
            op := 'activity.attendance.revoked';
            actor := NEW.revoked_by;
            reason_val := NEW.revoke_reason;
            bstate := OLD.status;
            astate := NEW.status;
        END IF;
    ELSIF TG_TABLE_NAME = 'activity_projection_tokens' THEN
        ttype := 'projection_token';
        act_id := NEW.activity_id;
        tid := NEW.id;
        IF TG_OP = 'INSERT' THEN
            op := 'activity.pulse.projection_rotated';
            source_val := 'web';
            actor := NEW.created_by;
            astate := 'active';
        ELSE
            op := 'activity.pulse.projection_revoked';
            bstate := 'active';
            astate := 'revoked';
            IF NEW.revoke_source IN ('activity_lifecycle', 'issuer_lifecycle') THEN
                source_val := 'system';
                actor := NULL;
                reason_val := NEW.revoke_source;
            ELSE
                source_val := 'web';
                actor := NEW.revoked_by;
            END IF;
        END IF;
    ELSIF TG_TABLE_NAME = 'activity_exports' THEN
        ttype := 'export';
        act_id := NEW.activity_id;
        tid := NEW.id;
        actor := NEW.actor_id;
        source_val := 'web';
        op := 'activity.export.generated';
        astate := NEW.kind || ':' || NEW.row_count::text;
    ELSE
        RETURN NULL;
    END IF;

    INSERT INTO activity_audit_events (
        correlation_id, operation, actor_source, actor_id, activity_id,
        target_type, target_id, target_user_id, before_state, after_state, reason
    ) VALUES (
        corr, op, source_val, actor, act_id,
        ttype, tid, tuser, bstate, astate, reason_val
    );
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION activity_audit_record_change() FROM PUBLIC;

CREATE TRIGGER audit_activity_insert AFTER INSERT ON activities
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_update AFTER UPDATE ON activities
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_organizer_insert AFTER INSERT ON activity_organizers
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_organizer_revoke AFTER UPDATE OF revoked_at ON activity_organizers
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_registration_change AFTER INSERT OR UPDATE OF status, note ON activity_registrations
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_checkpoint_insert AFTER INSERT ON activity_checkpoints
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_checkpoint_update AFTER UPDATE ON activity_checkpoints
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_session_insert AFTER INSERT ON activity_checkin_sessions
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_session_status AFTER UPDATE OF status ON activity_checkin_sessions
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_attendance_insert AFTER INSERT ON activity_attendance
    FOR EACH ROW WHEN (NEW.verification_method = 'manual')
    EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_attendance_revoke AFTER UPDATE OF status ON activity_attendance
    FOR EACH ROW WHEN (OLD.status = 'valid' AND NEW.status = 'revoked')
    EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_projection_insert AFTER INSERT ON activity_projection_tokens
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_projection_revoke AFTER UPDATE OF revoked_at ON activity_projection_tokens
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION activity_audit_record_change();
CREATE TRIGGER audit_activity_export_insert AFTER INSERT ON activity_exports
    FOR EACH ROW EXECUTE FUNCTION activity_audit_record_change();

COMMIT;
