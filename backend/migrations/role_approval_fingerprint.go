package migrations

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const roleApprovalFingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1 AND c.relkind = 'r' AND c.relname IN ('invitations','role_assignments','roles','permissions',
		'role_permissions','passkey_step_up','users','memberships')
), columns_found AS (
	SELECT a.*, o.relname, o.relowner, pg_catalog.pg_get_expr(d.adbin,d.adrelid) AS default_value
	FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
	LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
	WHERE a.attnum > 0 AND NOT a.attisdropped
), checks AS (
	SELECT o.relname, k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid WHERE k.contype = 'c' AND k.convalidated
), expected(table_name, hook, kind, attrs, conditional) AS (VALUES
	('invitations','invitation_guard_roles',23,'{}'::text[],false),
	('invitations','invitation_require_roles',17,'{used_at}',true),
	('role_assignments','rbac_guard_assignment',23,'{}',false),
	('role_assignments','rbac_end_access',17,'{revoked_at}',true),
	('role_assignments','rbac_guard_last_full',19,'{revoked_at}',true),
	('users','rbac_guard_last_full',19,'{status}',true),
	('memberships','rbac_guard_last_full',27,'{status,user_id}',false),
	('users','rbac_end_account_assignments',17,'{status}',true)
), bodies(hook, tokens) AS (VALUES
	('invitation_guard_roles',ARRAY['NEW.roles','OLD.roles','OLD.approval_access_id','OLD.approval_activity_id',
		'NEW.approval_assignment_id','rbac.assignment.grant','access_admin','activity_admin','FOR SHARE']),
	('invitation_require_roles',ARRAY['invitation.used','invitation.created','NEW.roles','role.granted','role_assignment_id',
		'correlation_id','actor_id = creator','reason = approval_reason','NEW.approval_access_id','NEW.approval_activity_id']),
	('rbac_guard_assignment',ARRAY['OLD.id','OLD.granted_at','OLD.revoked_at','OLD IS DISTINCT FROM NEW',
		'NEW.granted_by','membership_admin','activity_admin','access_admin','rbac.assignment.grant','FOR UPDATE','FOR SHARE']),
	('rbac_end_access',ARRAY['UPDATE role_assignments','access_admin','NEW.revoked_by','NEW.revoke_source','NEW.revoke_operator']),
	('rbac_guard_last_full',ARRAY['last_full_admin','access_admin','activity_admin','membership_admin','FOR UPDATE',
		'JOIN memberships','JOIN users','FOR SHARE']),
	('rbac_end_account_assignments',ARRAY['UPDATE role_assignments','account_lifecycle','revoked_at IS NULL','NEW.id'])
), functions AS (
	SELECT f.* FROM pg_catalog.pg_proc f JOIN pg_catalog.pg_namespace n ON n.oid = f.pronamespace
	WHERE n.nspname = $1 AND f.proname IN (SELECT hook FROM expected) AND f.pronargs = 0
), hooks AS (
	SELECT t.*, o.relname, o.relowner FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
	WHERE t.tgname IN (SELECT hook FROM expected) AND NOT t.tgisinternal
)
SELECT CASE WHEN NOT $2 THEN
	NOT EXISTS (SELECT FROM columns_found WHERE relname='invitations' AND attname IN ('roles','approval_access_id','approval_activity_id'))
	AND NOT EXISTS (SELECT FROM checks WHERE conname='invitations_roles_check' OR
		(conname='passkey_step_up_intent' AND (strpos(definition,'invitation_full_admin')>0 OR strpos(definition,'rbac_full_admin')>0)))
	AND NOT EXISTS (SELECT FROM functions) AND NOT EXISTS (SELECT FROM hooks)
ELSE
	EXISTS (SELECT FROM columns_found WHERE relname='invitations' AND attname='roles' AND atttypid='text[]'::regtype
		AND attnotnull AND default_value='''{}''::text[]' AND attgenerated='')
	AND (SELECT count(DISTINCT a.attname)=2 FROM columns_found a JOIN pg_catalog.pg_constraint k ON k.conrelid=a.attrelid
		JOIN columns_found p ON p.attrelid=k.confrelid AND p.relname='role_assignments' AND p.attname='id'
		WHERE a.relname='invitations' AND a.attname IN ('approval_access_id','approval_activity_id') AND a.atttypid='uuid'::regtype
		AND NOT a.attnotnull AND NOT a.atthasdef AND k.contype='f' AND k.convalidated AND NOT k.condeferrable
		AND k.conkey=ARRAY[a.attnum] AND k.confkey=ARRAY[p.attnum] AND k.confdeltype='a' AND k.confupdtype='a')
	AND EXISTS (SELECT FROM checks WHERE relname='invitations' AND conname='invitations_roles_check' AND NOT EXISTS (
		SELECT FROM unnest(ARRAY['roles','''{}''','account_type','''member''','approval_access_id IS NULL','approval_access_id IS NOT NULL',
			'approval_activity_id IS NULL','approval_activity_id IS NOT NULL','''access_admin''','''activity_admin''','''membership_admin''']) token
		WHERE strpos(definition, token)=0))
	AND EXISTS (SELECT FROM checks WHERE relname='roles' AND conname='roles_check' AND strpos(definition,'NOT requires_active_member')=0)
	AND (SELECT count(*)=2 FROM checks WHERE relname='role_assignments' AND strpos(definition,'''access_admin''')>0
		AND ((conname='role_assignments_web_grant_check' AND strpos(definition,'granted_by <> user_id')>0)
		OR (conname='role_assignments_web_revoke_check' AND strpos(definition,'revoked_by <> user_id')>0)))
	AND EXISTS (SELECT FROM checks WHERE relname='passkey_step_up' AND conname='passkey_step_up_intent'
		AND strpos(definition,'''rbac_full_admin''')>0 AND strpos(definition,'''invitation_full_admin''')>0
		AND strpos(definition,'''invitation_full_admin''') < strpos(definition,'NOT verified_by_otp')
		AND strpos(definition,'''rbac_full_admin''') < strpos(definition,'NOT verified_by_otp'))
	AND NOT EXISTS (SELECT FROM expected e JOIN bodies b USING (hook) WHERE NOT EXISTS (
		SELECT FROM hooks t JOIN functions f ON f.oid=t.tgfoid WHERE t.relname=e.table_name AND t.tgname=e.hook AND f.proname=e.hook
		AND t.tgtype=e.kind AND t.tgenabled IN ('O','A') AND (t.tgqual IS NOT NULL)=e.conditional
		AND t.tgdeferrable=(e.hook='invitation_require_roles') AND t.tginitdeferred=t.tgdeferrable
		AND e.attrs=ARRAY(SELECT attname::text FROM columns_found WHERE attrelid=t.tgrelid AND attnum=ANY(t.tgattr) ORDER BY attname)
		AND NOT f.prosecdef AND f.proowner=t.relowner AND format('search_path=%I, pg_temp',$1)=ANY(f.proconfig)
		AND NOT EXISTS (SELECT FROM unnest(b.tokens) token WHERE strpos(f.prosrc,token)=0)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl,pg_catalog.acldefault('f',f.proowner))) a
			WHERE a.grantee<>f.proowner AND a.privilege_type='EXECUTE')))
	AND NOT EXISTS (SELECT FROM objects o, LATERAL pg_catalog.aclexplode(o.relacl) a WHERE o.relname IN
		('roles','permissions','role_permissions','role_assignments') AND a.grantee<>o.relowner AND
		(a.privilege_type IN ('UPDATE','DELETE','TRUNCATE','TRIGGER','REFERENCES') OR
		(a.privilege_type='INSERT' AND (a.grantee=0 OR o.relname<>'role_assignments'))))
	AND NOT EXISTS (SELECT FROM columns_found c, LATERAL pg_catalog.aclexplode(c.attacl) a WHERE c.relname IN
		('roles','permissions','role_permissions','role_assignments') AND a.grantee<>c.relowner AND a.privilege_type='UPDATE'
		AND (a.grantee=0 OR NOT ((c.relname='roles' AND c.attname='id') OR (c.relname='role_permissions' AND c.attname='role_id')
		OR (c.relname='role_assignments' AND c.attname IN ('revoked_at','revoked_by','revoke_source','revoke_operator','revoke_reason')))))
END`

// CheckRoleSchema checks the complete directory, role lifecycle and invitation approval barriers as the runtime login.
// CheckRoleSchema 以运行角色核对完整权限目录、角色生命周期及邀请审批约束。
func CheckRoleSchema(ctx context.Context, pool *pgxpool.Pool) error {
	var schema string
	if err := pool.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil || schema == "" {
		return errors.New("cannot inspect current database schema for role verification")
	}
	for _, check := range []struct {
		query string
		args  []any
	}{
		{rbacStructureFingerprint, []any{schema, true, true, true}},
		{fmt.Sprintf(rbacCatalogFingerprint, pgx.Identifier{schema}.Sanitize()), []any{12}},
		{roleApprovalFingerprint, []any{schema, true}},
	} {
		var compatible bool
		if err := pool.QueryRow(ctx, check.query, check.args...).Scan(&compatible); err != nil || !compatible {
			return errors.New("cannot verify role approval schema 000012; check the schema and run migrate up before starting the API")
		}
	}
	return nil
}
