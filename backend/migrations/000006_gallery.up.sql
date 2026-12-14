BEGIN;

CREATE SCHEMA IF NOT EXISTS gallery;

CREATE TABLE IF NOT EXISTS gallery.access (
    user_id uuid PRIMARY KEY REFERENCES public.users(id) ON DELETE CASCADE,
    is_member boolean NOT NULL DEFAULT false,
    can_review boolean NOT NULL DEFAULT false
);

CREATE TABLE IF NOT EXISTS gallery.projects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id uuid NOT NULL REFERENCES public.users(id),
    request_id uuid NOT NULL,
    content jsonb NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn')),
    submitted_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (author_id, request_id)
);
CREATE INDEX IF NOT EXISTS gallery_publications ON gallery.projects (status, submitted_at DESC, id);
CREATE INDEX IF NOT EXISTS gallery_author ON gallery.projects (author_id, submitted_at DESC);

CREATE TABLE IF NOT EXISTS gallery.reviews (
    project_id uuid NOT NULL REFERENCES gallery.projects(id),
    reviewer_id uuid NOT NULL REFERENCES public.users(id),
    decision text NOT NULL CHECK (decision IN ('approved', 'rejected', 'withdrawn')),
    reason text NOT NULL CHECK (length(reason) <= 500 AND (decision = 'approved' OR btrim(reason) <> '')),
    reviewed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (project_id, decision)
);

-- The deployment bootstrap identifies the runtime role for this database.
-- 部署初始化为当前数据库指定运行角色。
DO $$
DECLARE
    app_role text := current_setting('gallery.app_role', true);
BEGIN
    IF nullif(app_role, '') IS NOT NULL THEN
        EXECUTE format('GRANT USAGE ON SCHEMA gallery TO %I', app_role);
        EXECUTE format('GRANT SELECT ON gallery.access TO %I', app_role);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE (status) ON gallery.projects TO %I', app_role);
        EXECUTE format('GRANT SELECT, INSERT ON gallery.reviews TO %I', app_role);
    END IF;
END $$;

COMMIT;
