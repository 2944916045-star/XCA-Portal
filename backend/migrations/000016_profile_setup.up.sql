BEGIN;

SELECT set_config('search_path', format('%I, pg_temp', current_schema()), true);

-- Neither a public label nor an existing membership establishes a private name or a setup obligation.
-- 公开显示名不能用作真实姓名，已有成员资格也不意味着需要初始化资料。
ALTER TABLE users ADD COLUMN profile_setup_pending boolean NOT NULL DEFAULT false;

-- Reject Unicode controls everywhere and all other Unicode whitespace at either end.
-- 拒绝所有 Unicode 控制字符以及首尾的其他 Unicode 空白字符。
ALTER TABLE account_profiles
    ADD COLUMN real_name text NOT NULL DEFAULT '',
    ADD CONSTRAINT account_profiles_real_name_check CHECK (
        char_length(real_name) <= 64
        AND real_name = btrim(real_name, U&' \00A0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200A\2028\2029\202F\205F\3000')
        AND real_name !~ '[\u0001-\u001F\u007F-\u009F]');

COMMIT;
