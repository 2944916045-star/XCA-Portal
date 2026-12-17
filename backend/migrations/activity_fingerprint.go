package migrations

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// activityStructureFingerprint verifies the D6 activity tables, projection token lifecycle columns, constraints, and audit protections.
// activityStructureFingerprint 核对 D6 活动数据表、投影令牌生命周期字段、约束与审计保护。
const activityStructureFingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1
), tables_found AS (
	SELECT relname FROM objects WHERE relkind = 'r' AND relname IN (
		'activities', 'activity_organizers', 'activity_registrations', 'activity_checkpoints',
		'activity_checkin_sessions', 'activity_checkin_challenges', 'activity_attendance',
		'activity_projection_tokens', 'activity_exports', 'activity_audit_events')
), checks AS (
	SELECT o.relname, k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid
	WHERE o.relkind = 'r' AND k.contype = 'c' AND k.convalidated
), recorder AS (
	SELECT f.* FROM pg_catalog.pg_proc f JOIN pg_catalog.pg_namespace n ON n.oid = f.pronamespace
	WHERE n.nspname = $1 AND f.proname = 'activity_audit_record_change' AND f.pronargs = 0
), triggers AS (
	SELECT o.relname, t.tgname, t.tgtype, t.tgfoid FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
	WHERE NOT t.tgisinternal AND t.tgenabled IN ('O','A')
), columns_found AS (
	SELECT o.relname, a.attname, a.atttypid, a.attnotnull FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid=o.oid
	WHERE a.attnum > 0 AND NOT a.attisdropped AND o.relname IN ('activities','activity_categories','activity_audit_events','activity_checkpoints')
)
SELECT CASE WHEN NOT $2 THEN
	NOT EXISTS (SELECT FROM tables_found)
	AND NOT EXISTS (SELECT FROM recorder)
ELSE
	(SELECT count(*) = 10 FROM tables_found)
	AND EXISTS (SELECT FROM columns_found WHERE relname='activity_audit_events' AND attname='activity_id' AND attnotnull <> $4)
	AND EXISTS (SELECT FROM checks WHERE relname='activity_audit_events' AND conname='activity_audit_events_operation_check'
		AND (strpos(definition, 'activity.category.created') > 0) = $4
		AND (strpos(definition, 'activity.category.updated') > 0) = $4
		AND (strpos(definition, 'activity.checkpoint.deleted') > 0) = $5)
	AND CASE WHEN NOT $4 THEN
		NOT EXISTS (SELECT FROM objects WHERE relname='activity_categories')
		AND NOT EXISTS (SELECT FROM columns_found WHERE relname='activities' AND attname='categories')
		AND EXISTS (SELECT FROM columns_found WHERE relname='activities' AND attname='category' AND attnotnull)
	ELSE
		NOT EXISTS (SELECT FROM columns_found WHERE relname='activities' AND attname='category')
		AND EXISTS (SELECT FROM columns_found WHERE relname='activities' AND attname='categories'
			AND atttypid='pg_catalog.text[]'::regtype AND attnotnull)
		AND (SELECT count(*)=3 FROM columns_found WHERE relname='activity_categories' AND attname IN ('code','name_zh','name_en')
			AND atttypid='pg_catalog.text'::regtype AND attnotnull)
		AND (SELECT count(*)=5 FROM checks WHERE (relname,conname) IN (
			('activities','activities_categories_check'), ('activity_audit_events','activity_audit_events_category_check'),
			('activity_categories','activity_categories_code_check'), ('activity_categories','activity_categories_name_zh_check'),
			('activity_categories','activity_categories_name_en_check')))
		AND (SELECT count(*)=2 FROM objects idx JOIN pg_catalog.pg_index i ON i.indexrelid=idx.oid
			WHERE i.indisunique AND i.indisvalid AND i.indpred IS NULL
			AND idx.relname IN ('activity_categories_name_zh_unique','activity_categories_name_en_unique'))
		AND EXISTS (SELECT FROM objects idx JOIN pg_catalog.pg_index i ON i.indexrelid=idx.oid
			WHERE idx.relname='activities_categories_gin' AND i.indisvalid)
		AND (SELECT count(*)=4 FROM triggers WHERE (relname,tgname,tgtype) IN (
			('activities','activities_validate_categories',23), ('activity_categories','activity_categories_no_truncate',34),
			('activity_categories','activity_categories_preserve_identity',27), ('activity_categories','activity_categories_audit_change',21))
			AND tgfoid=pg_catalog.to_regprocedure(format('%I.%I()', $1,
				CASE WHEN tgname='activity_categories_no_truncate' THEN 'audit_reject_change' ELSE tgname END)))
	END
	AND CASE WHEN NOT $5 THEN
		NOT EXISTS (SELECT FROM triggers WHERE tgname='audit_activity_checkpoint_delete')
	ELSE
		EXISTS (SELECT FROM triggers WHERE relname='activity_checkpoints' AND tgname='audit_activity_checkpoint_delete'
			AND tgtype=9 AND tgfoid=pg_catalog.to_regprocedure(format('%I.activity_audit_checkpoint_delete()', $1)))
	END
	AND CASE WHEN NOT $6 THEN
		NOT EXISTS (SELECT FROM columns_found WHERE relname='activity_checkpoints' AND attname='deleted_at')
		AND NOT EXISTS (SELECT FROM objects WHERE relname IN ('activity_current_checkpoints','activity_current_attendance'))
	ELSE
		EXISTS (SELECT FROM columns_found WHERE relname='activity_checkpoints' AND attname='deleted_at'
			AND atttypid='pg_catalog.timestamptz'::regtype AND NOT attnotnull)
		AND (SELECT count(*)=2 FROM objects WHERE relkind='v' AND 'security_invoker=true'=ANY(reloptions)
			AND relname IN ('activity_current_checkpoints','activity_current_attendance'))
		AND (SELECT count(*)=3 FROM triggers WHERE relname='activity_checkpoints' AND (tgname,tgtype,tgfoid) IN (
			('audit_activity_checkpoint_update',17,pg_catalog.to_regprocedure(format('%I.activity_audit_record_change()', $1))),
			('audit_activity_checkpoint_retire',17,pg_catalog.to_regprocedure(format('%I.activity_audit_checkpoint_delete()', $1))),
			('activity_preserve_deleted_checkpoint',27,pg_catalog.to_regprocedure(format('%I.audit_reject_change()', $1)))))
	END
	AND (SELECT count(*) = (CASE WHEN $5 THEN 2 WHEN $4 THEN 1 ELSE 0 END)
		FROM pg_catalog.pg_proc f JOIN pg_catalog.pg_namespace n ON n.oid=f.pronamespace
		WHERE n.nspname=$1 AND f.proname IN ('activity_categories_audit_change','activity_audit_checkpoint_delete')
		AND f.pronargs=0 AND f.prosecdef AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl, pg_catalog.acldefault('f', f.proowner))) a
			WHERE a.grantee=0 AND a.privilege_type='EXECUTE'))
	AND (SELECT count(*) = 2 AND bool_and(k.convalidated
			AND k.conname = concat(o.relname, '_rotation_seconds_check')
			AND translate(pg_catalog.pg_get_expr(k.conbin, k.conrelid), '()', '') =
				format('rotation_seconds >= %s AND rotation_seconds <= 120', CASE WHEN $3 THEN 8 ELSE 15 END))
		FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid AND k.contype = 'c' AND a.attnum = ANY(k.conkey)
		LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = o.oid AND d.adnum = a.attnum
		WHERE o.relkind = 'r' AND a.attname = 'rotation_seconds' AND a.attnotnull
		AND a.attnum > 0 AND NOT a.attisdropped AND a.atttypid = 'pg_catalog.int4'::pg_catalog.regtype
		AND ((o.relname = 'activity_checkpoints' AND pg_catalog.pg_get_expr(d.adbin, d.adrelid) = '30')
			OR (o.relname = 'activity_checkin_sessions' AND NOT a.atthasdef)))
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		WHERE o.relname = 'activity_projection_tokens' AND a.attname = 'expires_at'
		AND a.attnum > 0 AND NOT a.attisdropped AND a.attnotnull
		AND a.atttypid = 'pg_catalog.timestamptz'::pg_catalog.regtype)
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		WHERE o.relname = 'activity_projection_tokens' AND a.attname = 'revoke_source'
		AND a.attnum > 0 AND NOT a.attisdropped
		AND a.atttypid = 'pg_catalog.text'::pg_catalog.regtype)
	AND (SELECT count(*) = 4 FROM objects idx JOIN pg_catalog.pg_index i ON i.indexrelid = idx.oid
		JOIN objects o ON o.oid = i.indrelid WHERE i.indisvalid AND i.indisunique AND i.indpred IS NOT NULL
		AND (o.relname, idx.relname) IN (
			('activity_organizers', 'activity_organizers_active'),
			('activity_checkin_sessions', 'activity_checkin_sessions_live'),
			('activity_attendance', 'activity_attendance_valid'),
			('activity_projection_tokens', 'activity_projection_tokens_active')))
	AND EXISTS (SELECT FROM checks WHERE relname = 'activity_audit_events' AND conname = 'activity_audit_events_safe_text'
		AND strpos(definition, 'step_up_id') > 0 AND strpos(definition, '@') > 0)
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_policy p ON p.polrelid = o.oid
		WHERE o.relname = 'activity_audit_events' AND o.relrowsecurity AND NOT o.relforcerowsecurity
		AND p.polname = 'activity_audit_events_read' AND p.polcmd = 'r' AND p.polpermissive AND p.polroles = ARRAY[0::oid]
		AND pg_catalog.pg_get_expr(p.polqual, p.polrelid) = 'true'
		AND NOT EXISTS (SELECT FROM pg_catalog.pg_policy other WHERE other.polrelid = o.oid AND other.polcmd <> 'r')
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(o.relacl) a WHERE a.grantee <> o.relowner
			AND a.privilege_type IN ('INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'TRIGGER', 'REFERENCES')))
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE o.relname = 'activity_audit_events' AND t.tgname = 'activity_audit_events_immutable' AND t.tgtype = 58
		AND t.tgfoid = pg_catalog.to_regprocedure(format('%I.audit_reject_change()', $1))
		AND NOT t.tgisinternal AND t.tgenabled IN ('O', 'A'))
	AND EXISTS (SELECT FROM recorder f WHERE f.prosecdef AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl, pg_catalog.acldefault('f', f.proowner))) a
			WHERE a.grantee = 0 AND a.privilege_type = 'EXECUTE'))
	AND (SELECT count(*) = 8 FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE NOT t.tgisinternal AND t.tgenabled IN ('O', 'A') AND (o.relname, t.tgname) IN (
			('activities', 'activities_enforce_lifecycle'),
			('activities', 'activities_preserve_records'),
			('activities', 'activity_revoke_tokens_on_lifecycle'),
			('activity_organizers', 'activity_organizer_preserve_history'),
			('activity_organizers', 'activity_revoke_tokens_on_organizer_revoke'),
			('activity_attendance', 'activity_attendance_preserve_history'),
			('activity_projection_tokens', 'activity_projection_tokens_preserve_history'),
			('role_assignments', 'activity_revoke_tokens_on_role_revoke')))
END`

// activityLegacyV10Fingerprint matches ONLY the exact pre-hardening local v10 draft schema so controlled Down -> Up recovery succeeds without relaxing Up or corrupted-schema guards.
// activityLegacyV10Fingerprint 仅精确匹配硬化前的本地旧版 v10 草案结构，用于受控回退恢复，且绝不放宽启动或损坏结构检查。
const activityLegacyV10Fingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1
), tables_found AS (
	SELECT relname FROM objects WHERE relkind = 'r' AND relname IN (
		'activities', 'activity_organizers', 'activity_registrations', 'activity_checkpoints',
		'activity_checkin_sessions', 'activity_checkin_challenges', 'activity_attendance',
		'activity_projection_tokens', 'activity_exports', 'activity_audit_events')
), checks AS (
	SELECT o.relname, k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid
	WHERE o.relkind = 'r' AND k.contype = 'c' AND k.convalidated
), recorder AS (
	SELECT f.* FROM pg_catalog.pg_proc f JOIN pg_catalog.pg_namespace n ON n.oid = f.pronamespace
	WHERE n.nspname = $1 AND f.proname = 'activity_audit_record_change' AND f.pronargs = 0
)
SELECT (SELECT count(*) = 10 FROM tables_found)
	AND NOT EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		WHERE o.relname = 'activity_projection_tokens' AND a.attname IN ('expires_at', 'revoke_source')
		AND a.attnum > 0 AND NOT a.attisdropped)
	AND (SELECT count(*) = 4 FROM objects idx JOIN pg_catalog.pg_index i ON i.indexrelid = idx.oid
		JOIN objects o ON o.oid = i.indrelid WHERE i.indisvalid AND i.indisunique AND i.indpred IS NOT NULL
		AND (o.relname, idx.relname) IN (
			('activity_organizers', 'activity_organizers_active'),
			('activity_checkin_sessions', 'activity_checkin_sessions_live'),
			('activity_attendance', 'activity_attendance_valid'),
			('activity_projection_tokens', 'activity_projection_tokens_active')))
	AND EXISTS (SELECT FROM checks WHERE relname = 'activity_audit_events' AND conname = 'activity_audit_events_safe_text'
		AND strpos(definition, 'step_up_id') > 0 AND strpos(definition, '@') > 0)
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_policy p ON p.polrelid = o.oid
		WHERE o.relname = 'activity_audit_events' AND o.relrowsecurity AND NOT o.relforcerowsecurity
		AND p.polname = 'activity_audit_events_read' AND p.polcmd = 'r' AND p.polpermissive AND p.polroles = ARRAY[0::oid]
		AND pg_catalog.pg_get_expr(p.polqual, p.polrelid) = 'true'
		AND NOT EXISTS (SELECT FROM pg_catalog.pg_policy other WHERE other.polrelid = o.oid AND other.polcmd <> 'r')
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(o.relacl) a WHERE a.grantee <> o.relowner
			AND a.privilege_type IN ('INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'TRIGGER', 'REFERENCES')))
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE o.relname = 'activity_audit_events' AND t.tgname = 'activity_audit_events_immutable' AND t.tgtype = 58
		AND t.tgfoid = pg_catalog.to_regprocedure(format('%I.audit_reject_change()', $1))
		AND NOT t.tgisinternal AND t.tgenabled IN ('O', 'A'))
	AND EXISTS (SELECT FROM recorder f WHERE f.prosecdef AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl, pg_catalog.acldefault('f', f.proowner))) a
			WHERE a.grantee = 0 AND a.privilege_type = 'EXECUTE'))
	AND (SELECT count(*) = 4 FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE NOT t.tgisinternal AND t.tgenabled IN ('O', 'A') AND (o.relname, t.tgname) IN (
			('activities', 'activities_enforce_lifecycle'),
			('activities', 'activities_preserve_records'),
			('activity_organizers', 'activity_organizer_preserve_history'),
			('activity_attendance', 'activity_attendance_preserve_history')))
	AND NOT EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE NOT t.tgisinternal AND (o.relname, t.tgname) IN (
			('activities', 'activity_revoke_tokens_on_lifecycle'),
			('activity_organizers', 'activity_revoke_tokens_on_organizer_revoke'),
			('activity_projection_tokens', 'activity_projection_tokens_preserve_history'),
			('role_assignments', 'activity_revoke_tokens_on_role_revoke')))`

// CheckActivitySchema checks activity protections and Pulse rotation limits before the API starts.
// CheckActivitySchema 在后端启动前核对活动数据保护与签到换码间隔约束。
func CheckActivitySchema(ctx context.Context, pool *pgxpool.Pool) error {
	var schema string
	if err := pool.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil || schema == "" {
		return errors.New("cannot inspect current database schema for D6 activity verification")
	}
	var compatible bool
	if err := pool.QueryRow(ctx, activityStructureFingerprint, schema, true, true, true, true, true).Scan(&compatible); err != nil {
		return errors.New("cannot verify D6 activity database schema; run migrate up before starting the API")
	}
	if !compatible {
		return errors.New("database schema does not match activity migration 000017; back up the database and run migrate up before starting the API")
	}
	return nil
}
