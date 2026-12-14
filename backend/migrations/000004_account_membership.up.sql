BEGIN;

ALTER TABLE sessions ADD COLUMN authentication_method text
    CHECK (authentication_method IN ('email_otp', 'passkey'));

CREATE TABLE account_profiles (
    user_id uuid PRIMARY KEY REFERENCES users(id),
    bio text NOT NULL CHECK (char_length(bio) <= 280),
    avatar_style text NOT NULL CHECK (avatar_style IN ('default', 'ocean', 'forest', 'amber', 'slate')),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    version bigint NOT NULL DEFAULT 1 CHECK (version BETWEEN 1 AND 9007199254740991)
);

CREATE TABLE departments (
    slug text PRIMARY KEY CHECK (slug COLLATE "C" ~ '^[a-z][a-z0-9_-]*$'),
    name_zh text NOT NULL CHECK (name_zh <> ''),
    name_en text NOT NULL CHECK (name_en <> ''),
    position smallint NOT NULL UNIQUE
);
INSERT INTO departments (slug, name_zh, name_en, position) VALUES
    ('ai', 'AI 组', 'AI', 1),
    ('hardware', '硬件组', 'Hardware', 2),
    ('networks', '网络组', 'Networks', 3),
    ('events', '活动组', 'Events', 4);

CREATE TABLE memberships (
    user_id uuid PRIMARY KEY REFERENCES users(id),
    status text NOT NULL CHECK (status IN ('pending', 'active', 'suspended', 'left')),
    joined_at timestamptz,
    CHECK ((status <> 'pending' OR joined_at IS NULL) AND
           (status NOT IN ('active', 'suspended') OR joined_at IS NOT NULL))
);

CREATE TABLE membership_status_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES memberships(user_id),
    previous_status text CHECK (previous_status IN ('pending', 'active', 'suspended', 'left')),
    status text NOT NULL CHECK (status IN ('pending', 'active', 'suspended', 'left')),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (previous_status IS DISTINCT FROM status)
);
CREATE INDEX membership_status_history_user ON membership_status_history (user_id, id);

CREATE TABLE membership_departments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES memberships(user_id),
    department_slug text NOT NULL REFERENCES departments(slug),
    assigned_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at timestamptz CHECK (ended_at >= assigned_at)
);
CREATE UNIQUE INDEX membership_departments_current ON membership_departments (user_id, department_slug)
    WHERE ended_at IS NULL;

COMMIT;
