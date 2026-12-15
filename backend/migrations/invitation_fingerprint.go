package migrations

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

const invitationPresetFingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1 AND c.relkind = 'r' AND c.relname IN ('invitations','role_assignments')
), columns_found AS (
	SELECT a.*, o.relowner, pg_catalog.pg_get_expr(d.adbin, d.adrelid) AS default_value
	FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
	LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
	WHERE o.relname = 'invitations' AND a.attnum > 0 AND NOT a.attisdropped
), checks AS (
	SELECT k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid
	WHERE o.relname = 'invitations' AND k.contype = 'c' AND k.convalidated
), expected(table_name, hook, kind, tokens) AS (VALUES
	('invitations','invitation_guard_preset',23,ARRAY['xca.actor_id','xca.operator','xca.reason','NEW.token_digest',
		'NEW.approval_assignment_id := approval','OLD.approval_assignment_id','membership_admin','invitation.create',
		'membership.status.manage','department.assignment.manage','FOR SHARE','FOR KEY SHARE']),
	('role_assignments','invitation_preserve_approval',19,ARRAY['approval_assignment_id','OLD.id','check_violation']),
	('invitations','invitation_require_membership',17,ARRAY['invitation.used','invitation.created','correlation_id',
		'membership_status_history','membership.created','membership.status_changed','department.assigned','NEW.department_slugs'])
), functions AS (
	SELECT f.* FROM pg_catalog.pg_proc f JOIN pg_catalog.pg_namespace n ON n.oid = f.pronamespace
	WHERE n.nspname = $1 AND f.proname IN (SELECT hook FROM expected) AND f.pronargs = 0
), hooks AS (
	SELECT t.*, o.relname, o.relowner FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
	WHERE t.tgname IN (SELECT hook FROM expected) AND NOT t.tgisinternal
)
SELECT CASE WHEN NOT $2 THEN
	NOT EXISTS (SELECT FROM columns_found WHERE attname IN ('account_type','department_slugs','approval_assignment_id'))
	AND NOT EXISTS (SELECT FROM checks WHERE conname IN ('invitations_preset_check','invitations_departments_check'))
	AND NOT EXISTS (SELECT FROM hooks) AND NOT EXISTS (SELECT FROM functions)
ELSE
	EXISTS (SELECT FROM columns_found WHERE attname = 'account_type' AND atttypid = 'text'::regtype AND attnotnull
		AND default_value = '''portal''::text' AND attgenerated = '')
	AND EXISTS (SELECT FROM columns_found WHERE attname = 'department_slugs' AND atttypid = 'text[]'::regtype AND attnotnull
		AND default_value = '''{}''::text[]' AND attgenerated = '')
	AND EXISTS (SELECT FROM columns_found a JOIN pg_catalog.pg_constraint k ON k.conrelid = a.attrelid
		JOIN objects p ON p.oid = k.confrelid JOIN pg_catalog.pg_attribute id ON id.attrelid = p.oid AND id.attname = 'id'
		WHERE a.attname = 'approval_assignment_id' AND a.atttypid = 'uuid'::regtype AND NOT a.attnotnull AND NOT a.atthasdef
		AND k.contype = 'f' AND k.convalidated AND NOT k.condeferrable AND k.conkey = ARRAY[a.attnum]
		AND p.relname = 'role_assignments' AND k.confkey = ARRAY[id.attnum] AND k.confdeltype = 'a' AND k.confupdtype = 'a')
	AND EXISTS (SELECT FROM checks WHERE conname = 'invitations_preset_check' AND NOT EXISTS (SELECT FROM unnest(ARRAY[
		'account_type','''portal''','''member''','department_slugs','''{}''','request_id IS NOT NULL',
		'approval_assignment_id IS NULL','approval_assignment_id IS NOT NULL']) token WHERE strpos(definition, token) = 0))
	AND EXISTS (SELECT FROM checks WHERE conname = 'invitations_departments_check' AND NOT EXISTS (SELECT FROM unnest(ARRAY[
		'cardinality(department_slugs) <= 4','<@','''ai''','''events''','''hardware''','''networks''','array_ndims','array_lower',
		'department_slugs[1]','department_slugs[2]','department_slugs[3]','department_slugs[4]','COLLATE "C"','IS TRUE']) token
		WHERE strpos(definition, token) = 0))
	AND NOT EXISTS (SELECT FROM expected e WHERE NOT EXISTS (
		SELECT FROM hooks t JOIN functions f ON f.oid = t.tgfoid
		WHERE t.relname = e.table_name AND t.tgname = e.hook AND t.tgtype = e.kind AND f.proname = e.hook
		AND t.tgenabled IN ('O','A') AND (t.tgqual IS NULL) = (e.hook = 'invitation_guard_preset')
		AND t.tgdeferrable = (e.hook = 'invitation_require_membership') AND t.tginitdeferred = t.tgdeferrable
		AND CASE WHEN t.tgdeferrable THEN t.tgattr::text = (SELECT attnum::text FROM columns_found WHERE attname = 'used_at')
			ELSE t.tgattr::text = '' END
		AND NOT f.prosecdef AND f.proowner = t.relowner AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig)
		AND NOT EXISTS (SELECT FROM unnest(e.tokens) token WHERE strpos(f.prosrc, token) = 0)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl, pg_catalog.acldefault('f', f.proowner))) a
			WHERE a.grantee <> f.proowner AND a.privilege_type = 'EXECUTE')))
	AND NOT EXISTS (SELECT FROM objects o, LATERAL pg_catalog.aclexplode(o.relacl) a
		WHERE o.relname = 'invitations' AND a.grantee <> o.relowner AND
		(a.privilege_type IN ('UPDATE','DELETE','TRUNCATE','TRIGGER','REFERENCES') OR (a.grantee = 0 AND a.privilege_type = 'INSERT')))
	AND NOT EXISTS (SELECT FROM columns_found c, LATERAL pg_catalog.aclexplode(c.attacl) a
		WHERE a.grantee <> c.relowner AND a.privilege_type = 'UPDATE'
		AND (a.grantee = 0 OR c.attname NOT IN ('active_slot','used_at','revoked_at','user_id')))
END`

// CheckInvitationSchema verifies both the preset guards and their audit dependencies without access to schema_migrations.
// CheckInvitationSchema 无需访问迁移版本表即可核验邀请预设约束及其依赖的审计结构。
func CheckInvitationSchema(ctx context.Context, pool *pgxpool.Pool) error {
	var schema string
	if err := pool.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil || schema == "" {
		return errors.New("cannot inspect current database schema for invitation verification")
	}
	for _, query := range []string{auditStructureFingerprint, invitationStructureFingerprint, invitationPresetFingerprint} {
		var compatible bool
		if err := pool.QueryRow(ctx, query, schema, true).Scan(&compatible); err != nil {
			return errors.New("cannot verify invitation database schema; run migrate up before starting the API")
		}
		if !compatible {
			return errors.New("database schema does not match invitation migration 000011; check the schema and run migrate up before starting the API")
		}
	}
	return nil
}
