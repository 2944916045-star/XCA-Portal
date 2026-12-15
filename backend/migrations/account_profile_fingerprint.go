package migrations

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The login address stays on users and must remain unique when profile updates can change it.
// 登录邮箱仍存放在 users 表中，允许从个人资料修改时仍须保证唯一。
const accountProfileFingerprint = `WITH fields AS (
	SELECT c.relname, a.attrelid, a.attnum, a.attname, a.atttypid, a.attnotnull, a.atthasdef,
		pg_catalog.pg_get_expr(d.adbin, d.adrelid) AS default_expr
	FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
	LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
	WHERE n.nspname = $1 AND c.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped
		AND ((c.relname = 'account_profiles' AND a.attname IN ('college','major','class_name'))
			OR (c.relname = 'email_challenges' AND a.attname = 'profile_request')
			OR (c.relname = 'users' AND a.attname = 'email'))
), checks AS (
	SELECT k.conname, k.convalidated, replace(pg_catalog.pg_get_expr(k.conbin, k.conrelid), '::text', '') AS rule
	FROM pg_catalog.pg_constraint k WHERE k.contype = 'c' AND EXISTS (
		SELECT FROM fields f WHERE f.relname <> 'users' AND f.attrelid = k.conrelid AND f.attnum = ANY(k.conkey))
)
SELECT EXISTS (SELECT FROM fields f JOIN pg_catalog.pg_constraint k ON k.conrelid = f.attrelid
		WHERE f.relname = 'users' AND f.attnotnull AND f.atttypid = 'pg_catalog.text'::regtype
		AND k.contype = 'u' AND k.conkey = ARRAY[f.attnum] AND k.convalidated AND NOT k.condeferrable
		AND pg_catalog.has_column_privilege(f.attrelid, f.attnum, 'UPDATE'))
	AND CASE WHEN NOT $2 THEN
		NOT EXISTS (SELECT FROM fields WHERE relname <> 'users')
	ELSE
		(SELECT count(*) = 3 FROM fields WHERE relname = 'account_profiles' AND attnotnull
			AND atttypid = 'pg_catalog.text'::regtype AND default_expr = $value$''::text$value$
			AND pg_catalog.has_column_privilege(attrelid, attnum, 'SELECT')
			AND pg_catalog.has_column_privilege(attrelid, attnum, 'INSERT')
			AND pg_catalog.has_column_privilege(attrelid, attnum, 'UPDATE'))
		AND EXISTS (SELECT FROM fields WHERE relname = 'email_challenges' AND NOT attnotnull
			AND atttypid = 'pg_catalog.bytea'::regtype AND NOT atthasdef
			AND pg_catalog.has_column_privilege(attrelid, attnum, 'SELECT')
			AND pg_catalog.has_column_privilege(attrelid, attnum, 'INSERT'))
		AND (SELECT count(*) = 2 FROM checks)
		AND EXISTS (SELECT FROM checks WHERE conname = 'account_profiles_education_check' AND convalidated
			AND translate(rule, '()', '') = translate($rule$(college = '') = (major = '') AND char_length(college) <= 64 AND char_length(major) <= 64 AND char_length(class_name) <= 64$rule$, '()', ''))
		AND EXISTS (SELECT FROM checks WHERE conname = 'email_challenges_profile_purpose' AND convalidated
			AND rule = '((profile_request IS NULL) OR ((octet_length(profile_request) = 32) AND (reauth_request IS NULL) AND (invitation_id IS NULL) AND (user_id IS NOT NULL)))')
	END`

// CheckAccountProfileSchema verifies profile storage and code isolation as the API login.
// CheckAccountProfileSchema 以 API 运行角色核验资料字段和验证码用途隔离。
func CheckAccountProfileSchema(ctx context.Context, pool *pgxpool.Pool) error {
	var schema string
	if err := pool.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil || schema == "" {
		return errors.New("cannot inspect current database schema for account profile verification")
	}
	var compatible bool
	if err := pool.QueryRow(ctx, accountProfileFingerprint, schema, true).Scan(&compatible); err != nil || !compatible {
		return errors.New("cannot verify account profile schema 000013; check runtime grants and run migrate up before starting the API")
	}
	return nil
}
