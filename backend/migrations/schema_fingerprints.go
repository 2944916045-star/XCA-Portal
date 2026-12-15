package migrations

// These are migration fingerprints, not the application's evolving authorization catalog.
// 这些指纹识别已经发布的迁移，不随应用的当前权限目录变化。
const rbacStructureFingerprint = `WITH objects AS (
	SELECT c.oid, c.relname, c.relkind, c.relnamespace FROM pg_catalog.pg_class c
	JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = $1
), checks AS (
	SELECT o.relname, k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON o.oid = k.conrelid
	WHERE o.relkind = 'r' AND k.contype = 'c' AND k.convalidated
)
SELECT (SELECT count(*) = 4 FROM objects WHERE relkind = 'r'
		AND relname IN ('roles', 'permissions', 'role_permissions', 'role_assignments'))
	AND EXISTS (SELECT FROM checks WHERE relname = 'roles' AND strpos(definition, 'web_delegable') > 0
		AND strpos(definition, 'requires_active_member') > 0 AND strpos(definition, '''access_admin''') > 0
		AND strpos(definition, '''membership_admin''') > 0
		AND (strpos(definition, '''activity_admin''') > 0) = $4)
	AND EXISTS (SELECT FROM checks WHERE relname = 'role_assignments' AND strpos(definition, 'scope') > 0
		AND strpos(definition, '''global''') > 0)
	AND EXISTS (SELECT FROM objects idx JOIN pg_catalog.pg_index i ON i.indexrelid = idx.oid
		JOIN objects o ON o.oid = i.indrelid WHERE idx.relname = 'role_assignments_current' AND o.relname = 'role_assignments'
		AND i.indisvalid AND i.indisunique AND i.indpred IS NOT NULL)
	AND EXISTS (SELECT FROM checks WHERE relname = 'passkey_step_up' AND conname = 'passkey_step_up_intent'
		AND NOT EXISTS (SELECT FROM unnest(ARRAY['''register''', '''revoke''', '''rbac_grant''', '''rbac_revoke''',
			'operation_target IS NULL', 'operation_target IS NOT NULL', '''^[0-9a-f]{64}$''',
			'NOT verified_by_otp', 'credential_id IS NULL']) token WHERE strpos(definition, token) = 0)
		AND (strpos(definition, '''membership_status''') > 0) = $2
		AND (strpos(definition, '''invitation_create''') > 0) = $3
		AND (strpos(definition, '''invitation_revoke''') > 0) = $3
		AND (strpos(definition, '''activity_checkin''') > 0) = $4
		AND (strpos(definition, '''activity_cancel''') > 0) = $4
		AND (strpos(definition, '''activity_archive''') > 0) = $4
		AND (strpos(definition, '''activity_organizer''') > 0) = $4
		AND (strpos(definition, '''activity_attendance_override''') > 0) = $4)
	AND (SELECT count(*) = 2 FROM checks WHERE (relname, conname) IN (
		('permissions', 'permissions_id_check'), ('role_permissions', 'role_permissions_check'))
		AND (strpos(definition, '''audit.membership.read''') > 0) = $2
		AND (strpos(definition, '''audit.rbac.read''') > 0) = $2
		AND (strpos(definition, '''invitation.read''') > 0) = $3
		AND (strpos(definition, '''invitation.create''') > 0) = $3
		AND (strpos(definition, '''invitation.revoke''') > 0) = $3
		AND (strpos(definition, '''activity.manage''') > 0) = $4
		AND (strpos(definition, '''activity.publish''') > 0) = $4
		AND (strpos(definition, '''activity.registration.manage''') > 0) = $4
		AND (strpos(definition, '''activity.attendance.manage''') > 0) = $4
		AND (strpos(definition, '''activity.audit.read''') > 0) = $4
		AND NOT EXISTS (SELECT FROM unnest(ARRAY['''membership.read''', '''membership.status.manage''',
			'''department.assignment.manage''', '''rbac.catalog.read''', '''rbac.assignment.read''',
			'''rbac.assignment.grant''', '''rbac.assignment.revoke''']) token WHERE strpos(definition, token) = 0))
	AND (SELECT count(*) = 2 FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		JOIN pg_catalog.pg_proc f ON f.oid = t.tgfoid AND f.pronamespace = o.relnamespace AND f.proname = t.tgname
		WHERE NOT t.tgisinternal AND t.tgenabled IN ('O', 'A') AND (o.relname, t.tgname, t.tgtype) IN (
			('role_assignments', 'rbac_preserve_assignment_history', 11), ('memberships', 'rbac_end_membership_assignments', 17)))
	AND ($2 OR (NOT EXISTS (SELECT FROM objects WHERE relname = 'audit_events')
		AND NOT EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON o.oid = a.attrelid
			WHERE o.relname = 'memberships' AND a.attname = 'version' AND NOT a.attisdropped)))`

const rbacCatalogFingerprint = `WITH matrix(role_id, permission_id, introduced) AS (VALUES
	('access_admin', 'rbac.catalog.read', 5), ('access_admin', 'rbac.assignment.read', 5),
	('access_admin', 'rbac.assignment.grant', 5), ('access_admin', 'rbac.assignment.revoke', 5),
	('membership_admin', 'membership.read', 5), ('membership_admin', 'membership.status.manage', 5),
	('membership_admin', 'department.assignment.manage', 5),
	('membership_admin', 'audit.membership.read', 6), ('access_admin', 'audit.rbac.read', 6),
	('membership_admin', 'invitation.read', 7), ('membership_admin', 'invitation.create', 7),
	('membership_admin', 'invitation.revoke', 7),
	('activity_admin', 'activity.manage', 10), ('activity_admin', 'activity.publish', 10),
	('activity_admin', 'activity.registration.manage', 10), ('activity_admin', 'activity.attendance.manage', 10),
	('activity_admin', 'activity.audit.read', 10)
), expected AS (SELECT role_id, permission_id FROM matrix WHERE introduced <= $1::int),
expected_roles AS (
	SELECT id, requires_active_member, web_delegable FROM (VALUES
 		('access_admin', $1::int >= 12, false, 5), ('membership_admin', true, true, 5), ('activity_admin', true, true, 10)
	) AS r(id, requires_active_member, web_delegable, introduced) WHERE introduced <= $1::int
)
SELECT NOT EXISTS (SELECT FROM expected_roles e FULL JOIN %[1]s.roles r
		USING (id, requires_active_member, web_delegable) WHERE e.id IS NULL OR r.id IS NULL)
	AND NOT EXISTS (SELECT FROM expected e FULL JOIN %[1]s.permissions p ON p.id = e.permission_id
		WHERE p.id IS NULL OR e.permission_id IS NULL)
	AND NOT EXISTS (SELECT FROM expected e FULL JOIN %[1]s.role_permissions rp USING (role_id, permission_id)
		WHERE rp.role_id IS NULL OR e.role_id IS NULL)`

const auditStructureFingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1 AND c.relkind = 'r'
), columns_expected(name, typ, required) AS (VALUES
	('id', 'uuid', true), ('domain', 'text', true), ('operation', 'text', true), ('actor_source', 'text', true),
	('actor_id', 'uuid', false), ('operator', 'text', false), ('target_type', 'text', true), ('target_user_id', 'uuid', NOT $2),
	('department_assignment_id', 'int8', false), ('department_slug', 'text', false), ('role_assignment_id', 'uuid', false),
	('role_id', 'text', false), ('before_state', 'text', false), ('after_state', 'text', true), ('reason', 'text', false),
	('correlation_id', 'uuid', true), ('upstream_event_id', 'uuid', false), ('occurred_at', 'timestamptz', true)
), triggers_expected(table_name, trigger_name, kind) AS (VALUES
	('memberships', 'audit_membership_insert', 5), ('memberships', 'audit_membership_status', 17),
	('memberships', 'membership_advance_version', 23), ('membership_departments', 'membership_preserve_department_interval', 27),
	('membership_departments', 'audit_department_insert_ended', 5), ('role_assignments', 'audit_role_insert_revoked', 5),
	('membership_departments', 'audit_department_insert', 5), ('membership_departments', 'audit_department_end', 17),
	('role_assignments', 'audit_role_insert', 5), ('role_assignments', 'audit_role_end', 17), ('users', 'audit_account_disable', 17)
), checks AS (
	SELECT o.relname, k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid WHERE k.contype = 'c' AND k.convalidated
)
SELECT EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		WHERE o.relname = 'memberships' AND a.attname = 'version' AND a.attnotnull AND pg_catalog.pg_get_expr(d.adbin, d.adrelid) = '1'
		AND NOT a.attisdropped AND a.atttypid = 'pg_catalog.int8'::regtype)
	AND EXISTS (SELECT FROM checks WHERE relname = 'memberships' AND conname = 'memberships_version_check'
		AND strpos(definition, '9007199254740991') > 0)
	AND (SELECT count(*) = 3 FROM checks WHERE relname = 'audit_events'
		AND (strpos(definition, '''invitation') > 0) = $2 AND (
			(conname = 'audit_events_actor_check' AND strpos(definition, 'actor_source') > 0 AND strpos(definition, 'reason') > 0)
			OR (conname = 'audit_events_target_check' AND strpos(definition, 'department_assignment_id') > 0
				AND strpos(definition, 'role_assignment_id') > 0 AND (strpos(definition, 'invitation_id') > 0) = $2)
			OR (conname = 'audit_events_operation_check' AND NOT EXISTS (SELECT FROM unnest(ARRAY[
				'''membership.created''', '''membership.status_changed''', '''department.assigned''', '''department.ended''',
				'''role.granted''', '''role.revoked''', '''role.bootstrap''', '''role.recover''', '''account.disabled''']) token
				WHERE strpos(definition, token) = 0) AND NOT EXISTS (SELECT FROM unnest(ARRAY[
				'''invitation.created''', '''invitation.revoked''', '''invitation.used''']) token WHERE (strpos(definition, token) > 0) <> $2))))
	AND (SELECT count(*) = 2 FROM checks WHERE relname = 'audit_events' AND strpos(definition, '[[:cntrl:]]') > 0
		AND conname IN ('audit_events_reason_check','audit_events_operator_check'))
	AND (SELECT count(*) = 7 + $2::boolean::int FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid
		WHERE o.relname = 'audit_events' AND k.contype = 'f' AND k.convalidated AND k.confdeltype = 'a' AND k.confupdtype = 'a')
	AND (SELECT count(*) = 5 FROM objects o JOIN pg_catalog.pg_index i ON i.indrelid = o.oid
		JOIN pg_catalog.pg_class idx ON idx.oid = i.indexrelid WHERE o.relname = 'audit_events' AND i.indisvalid
		AND idx.relname IN ('audit_events_domain_time','audit_events_target_time','audit_events_actor_time',
			'audit_events_operation_time','audit_events_correlation'))
	AND (SELECT count(*) = 18 + $2::boolean::int FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		WHERE o.relname = 'audit_events' AND a.attnum > 0 AND NOT a.attisdropped)
	AND NOT EXISTS (SELECT FROM columns_expected e WHERE NOT EXISTS (
		SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		WHERE o.relname = 'audit_events' AND a.attname = e.name AND NOT a.attisdropped
		AND a.attnotnull = e.required AND a.atttypid = ('pg_catalog.' || e.typ)::regtype))
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
		JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid AND k.contype = 'p' AND k.conkey = ARRAY[a.attnum]
		WHERE o.relname = 'audit_events' AND a.attname = 'id' AND a.atthasdef)
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_policy p ON p.polrelid = o.oid
		WHERE o.relname = 'audit_events' AND o.relrowsecurity AND NOT o.relforcerowsecurity
		AND p.polname = 'audit_events_read' AND p.polcmd = 'r' AND p.polpermissive AND p.polroles = ARRAY[0::oid]
		AND pg_catalog.pg_get_expr(p.polqual, p.polrelid) = 'true'
		AND NOT EXISTS (SELECT FROM pg_catalog.pg_policy other WHERE other.polrelid = o.oid AND other.polcmd <> 'r')
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(o.relacl) a WHERE a.grantee <> o.relowner
			AND a.privilege_type IN ('INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'TRIGGER', 'REFERENCES')))
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE o.relname = 'audit_events' AND t.tgname = 'audit_events_immutable' AND t.tgtype = 58
		AND t.tgfoid = pg_catalog.to_regprocedure(format('%I.audit_reject_change()', $1))
		AND NOT t.tgisinternal AND t.tgenabled IN ('O', 'A'))
	AND NOT EXISTS (SELECT FROM triggers_expected e WHERE NOT EXISTS (
		SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		JOIN pg_catalog.pg_proc f ON f.oid = t.tgfoid AND f.pronamespace = o.relnamespace
		WHERE o.relname = e.table_name AND t.tgname = e.trigger_name AND NOT t.tgisinternal AND t.tgenabled IN ('O', 'A')
		AND t.tgtype = e.kind AND CASE WHEN e.trigger_name IN ('membership_advance_version','membership_preserve_department_interval')
			THEN f.proname = e.trigger_name ELSE f.proname = 'audit_record_change' AND f.prosecdef
			AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig) END))`

// A partial upgrade is unsafe in either direction, including when only the recorded version was rolled back.
// 若只回退了版本号或只完成部分升级，继续迁移和回退都不安全。
const invitationStructureFingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1
), columns_found AS (
	SELECT o.relname, a.* FROM objects o JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid
	WHERE o.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped
), hooks AS (
	SELECT t.* FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
	WHERE o.relname = 'invitations' AND NOT t.tgisinternal
), recorder AS (
	SELECT f.* FROM pg_catalog.pg_proc f JOIN pg_catalog.pg_namespace n ON n.oid = f.pronamespace
	WHERE n.nspname = $1 AND f.proname = 'audit_invitation_change' AND f.pronargs = 0
), privacy AS (
	SELECT pg_catalog.pg_get_constraintdef(k.oid) AS definition FROM objects o
	JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid WHERE o.relname = 'audit_events'
	AND k.contype = 'c' AND k.conname = 'audit_events_safe_text'
)
SELECT (SELECT count(*) = 11 FROM columns_found WHERE relname = 'invitations' AND (attname, atttypid, attnotnull) IN (
		('id','uuid'::regtype,true), ('token_digest','bytea'::regtype,true), ('email','text'::regtype,true),
		('login_name','text'::regtype,true), ('display_name','text'::regtype,true), ('created_at','timestamptz'::regtype,true),
		('expires_at','timestamptz'::regtype,true), ('revoked_at','timestamptz'::regtype,false),
		('used_at','timestamptz'::regtype,false), ('user_id','uuid'::regtype,false), ('active_slot','bool'::regtype,true)))
	AND CASE WHEN NOT $2 THEN
		NOT EXISTS (SELECT FROM columns_found WHERE relname = 'invitations' AND attname = 'request_id')
		AND NOT EXISTS (SELECT FROM recorder) AND NOT EXISTS (SELECT FROM privacy)
		AND NOT EXISTS (SELECT FROM hooks WHERE tgname IN ('audit_invitation_insert', 'audit_invitation_transition'))
		AND NOT EXISTS (SELECT FROM objects WHERE relname IN ('invitations_created', 'audit_events_invitation_operation'))
	ELSE
		EXISTS (SELECT FROM columns_found a JOIN pg_catalog.pg_constraint k ON k.conrelid = a.attrelid
			WHERE a.relname = 'invitations' AND a.attname = 'request_id' AND a.atttypid = 'uuid'::regtype
			AND NOT a.attnotnull AND NOT a.atthasdef AND k.contype = 'u' AND k.conkey = ARRAY[a.attnum])
		AND EXISTS (SELECT FROM columns_found a JOIN pg_catalog.pg_constraint k ON k.conrelid = a.attrelid
			JOIN columns_found i ON i.attrelid = k.confrelid AND i.relname = 'invitations' AND i.attname = 'id'
			WHERE a.relname = 'audit_events' AND a.attname = 'invitation_id' AND a.atttypid = 'uuid'::regtype
			AND NOT a.attnotnull AND k.contype = 'f' AND k.convalidated AND k.conkey = ARRAY[a.attnum]
			AND k.confkey = ARRAY[i.attnum] AND k.confdeltype = 'a' AND k.confupdtype = 'a')
		AND (SELECT count(*) = 2 FROM objects idx JOIN pg_catalog.pg_index i ON i.indexrelid = idx.oid
			JOIN objects o ON o.oid = i.indrelid WHERE i.indisvalid AND (o.relname, idx.relname, i.indisunique) IN (
				('invitations', 'invitations_created', false), ('audit_events', 'audit_events_invitation_operation', true)))
		AND EXISTS (SELECT FROM privacy WHERE NOT EXISTS (SELECT FROM unnest(ARRAY[
			'operator', 'reason', '!~*', '@', '{43}', '{6}', 'cookie', 'authorization', 'password', 'step_up_id']) token
			WHERE strpos(definition, token) = 0))
		AND (SELECT count(*) = 2 FROM hooks t JOIN recorder f ON t.tgfoid = f.oid
			WHERE t.tgenabled IN ('O','A') AND f.prosecdef AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig)
			AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl, pg_catalog.acldefault('f', f.proowner))) a
				WHERE a.grantee = 0 AND a.privilege_type = 'EXECUTE')
			AND ((t.tgname = 'audit_invitation_insert' AND t.tgtype = 5 AND t.tgqual IS NULL)
				OR (t.tgname = 'audit_invitation_transition' AND t.tgtype = 17 AND t.tgqual IS NOT NULL
					AND (SELECT count(*) = 4 FROM columns_found WHERE attrelid = t.tgrelid AND attnum = ANY(t.tgattr)
						AND attname IN ('used_at','revoked_at','user_id','request_id')))))
	END`
