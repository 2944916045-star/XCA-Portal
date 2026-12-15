//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

const inviteRoles = `INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at,account_type,
	department_slugs,request_id,approval_access_id,approval_activity_id,roles)
	VALUES(decode(repeat('43',32),'hex'),'member@example.invalid','new-member','Member',now()+interval '1 day',`

const globalInvitation = inviteRoles + `'member','{ai}',gen_random_uuid(),NULL,NULL,'{access_admin,activity_admin,membership_admin}');`

const secondMember = `INSERT INTO users(email,login_name,display_name) VALUES ('second@example.invalid','second','Second');
	INSERT INTO memberships(user_id,status,joined_at) SELECT id,'active',now() FROM users WHERE login_name='second';`

const grantSecondOrdinary = `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
	SELECT u.id,r.id,'global','cli','ops','second operator' FROM users u CROSS JOIN roles r
	WHERE u.login_name='second' AND r.id IN ('activity_admin','membership_admin');`

const grantSecondAccess = `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
	SELECT id,'access_admin','global','cli','ops','second operator' FROM users WHERE login_name='second';`

const revokeActivity = `UPDATE role_assignments SET revoked_at=clock_timestamp(), revoke_source='cli',
	revoke_operator='ops',revoke_reason='rotation' WHERE role_id='activity_admin' AND revoked_at IS NULL
	AND user_id=(SELECT id FROM users WHERE login_name='approver');`

func TestRoleInvitationRequiresOriginalGlobalApprovals(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, presetApprover)
	assertPostgresCode(t, c, "23514", approveMember+globalInvitation)
	execPreset(t, c, completeApprover)
	for _, values := range []string{
		`'portal','{}',gen_random_uuid(),NULL,NULL,'{membership_admin}'`,
		`'member','{}',gen_random_uuid(),gen_random_uuid(),NULL,'{activity_admin}'`,
		`'member','{}',gen_random_uuid(),NULL,gen_random_uuid(),'{activity_admin}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'{access_admin}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'{access_admin,membership_admin}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'{membership_admin,activity_admin}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'{activity_admin,activity_admin}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'{NULL}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'{{activity_admin}}'`,
		`'member','{}',gen_random_uuid(),NULL,NULL,'[0:0]={activity_admin}'`,
	} {
		assertPostgresCode(t, c, "23514", approveMember+inviteRoles+values+`);`)
	}
	const missingPermission = `DELETE FROM role_permissions WHERE permission_id='rbac.assignment.grant';`
	assertPostgresCode(t, c, "23514", missingPermission+approveMember+globalInvitation)
	execPreset(t, c, approveMember+globalInvitation)
	for _, change := range []string{
		`UPDATE invitations SET roles='{membership_admin}'`, `UPDATE invitations SET approval_activity_id=approval_access_id`,
		`UPDATE invitations SET approval_access_id=approval_activity_id`, `UPDATE role_assignments SET grant_reason='rewritten'`,
		`UPDATE role_assignments SET grant_operator='other' WHERE role_id='activity_admin'`,
	} {
		assertPostgresCode(t, c, "23514", change)
	}
	finish := approveMember + activatePreset + assignPreset + grantFromInvitation("activity_admin") +
		grantFromInvitation("membership_admin") + grantFromInvitation("access_admin")
	assertPostgresCode(t, c, "23514", missingPermission+consumePreset+
		`INSERT INTO role_permissions VALUES('access_admin','rbac.assignment.grant');`+finish)
	execPreset(t, c, secondMember+grantSecondOrdinary+grantSecondAccess+revokeActivity)
	assertPostgresCode(t, c, "23514", `UPDATE role_assignments SET revoked_at=NULL,revoke_source=NULL,revoke_operator=NULL,
		revoke_reason=NULL WHERE role_id='access_admin' AND revoked_at IS NOT NULL`)
	execPreset(t, c, completeApprover)
	assertPostgresCode(t, c, "23514", consumePreset+finish)
	requirePreset(t, c, "regrant changed approval identity", `SELECT a.revoked_at IS NOT NULL AND b.revoked_at IS NOT NULL
		AND m.revoked_at IS NULL AND i.active_slot AND i.user_id IS NULL
		AND NOT EXISTS (SELECT FROM users WHERE login_name='new-member')
		FROM invitations i JOIN role_assignments a ON a.id=i.approval_access_id AND a.role_id='access_admin'
		JOIN role_assignments b ON b.id=i.approval_activity_id AND b.role_id='activity_admin'
		JOIN role_assignments m ON m.id=i.approval_assignment_id AND m.role_id='membership_admin'`)
	execPreset(t, c, `UPDATE invitations SET active_slot=false,revoked_at=clock_timestamp()`)
	refuseRoleDowngrade(t, dsn, c)
}

func grantFromInvitation(role string) string {
	return `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,granted_by,grant_reason)
		SELECT i.user_id,'` + role + `','global','web',u.id,'approved intake' FROM invitations i CROSS JOIN users u
		WHERE u.login_name='approver';`
}

func TestRoleInvitationRequiresExactAuditedActivationAsRuntime(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	runtime := migrateWithRuntimeLogin(t, owner, dsn)
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("cannot parse isolated test configuration")
	}
	cfg.ConnConfig = runtime.Config()
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("cannot create restricted runtime pool")
	}
	defer pool.Close()
	if err := migrations.CheckRoleSchema(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	requirePreset(t, runtime, "role catalog or approvals writable by runtime", `SELECT
		NOT has_table_privilege('roles','UPDATE,DELETE,INSERT') AND NOT has_table_privilege('role_permissions','UPDATE,DELETE,INSERT')
		AND NOT has_table_privilege('role_assignments','UPDATE,DELETE,TRIGGER,TRUNCATE,REFERENCES')
		AND NOT has_function_privilege('invitation_guard_roles()','EXECUTE')
		AND NOT has_function_privilege('invitation_require_roles()','EXECUTE')
		AND NOT has_function_privilege('rbac_guard_assignment()','EXECUTE')`)
	execPreset(t, runtime, presetApprover+completeApprover+approveMember+globalInvitation)
	for _, rewrite := range []string{`UPDATE invitations SET roles='{}'`, `UPDATE invitations SET approval_access_id=NULL`,
		`UPDATE invitations SET approval_activity_id=NULL`, `UPDATE role_assignments SET granted_by=NULL`,
		`DELETE FROM role_assignments`, `DELETE FROM role_permissions`} {
		assertPostgresCode(t, runtime, "42501", rewrite)
	}
	const provision = consumePreset + approveMember + activatePreset + assignPreset
	ordinary := grantFromInvitation("membership_admin") + grantFromInvitation("activity_admin")
	access := grantFromInvitation("access_admin")
	for _, grants := range []string{
		"", ordinary, access + ordinary,
		ordinary + strings.Replace(access, "approved intake", "different reason", 1),
		ordinary + `SELECT set_config('xca.correlation_id',gen_random_uuid()::text,true);` + access,
		ordinary + `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
			SELECT user_id,'access_admin','global','cli','ops','approved intake' FROM invitations;`,
	} {
		assertPostgresCode(t, runtime, "23514", provision+grants)
		requirePreset(t, runtime, "failed role activation left partial data", `SELECT active_slot AND used_at IS NULL AND user_id IS NULL
			AND NOT EXISTS (SELECT FROM users WHERE login_name='new-member') AND NOT EXISTS (SELECT FROM membership_departments)
			AND (SELECT count(*)=3 FROM role_assignments) AND NOT EXISTS (SELECT FROM audit_events WHERE operation='invitation.used')
			FROM invitations`)
	}
	execPreset(t, owner, `ALTER TABLE audit_events ADD CONSTRAINT reject_access_grant
		CHECK (operation<>'role.granted' OR role_id<>'access_admin' OR actor_source<>'web') NOT VALID`)
	assertPostgresCode(t, runtime, "23514", provision+ordinary+access)
	requirePreset(t, owner, "failed audit left an account or consumed the invite", `SELECT active_slot AND used_at IS NULL
		AND NOT EXISTS (SELECT FROM users WHERE login_name='new-member') FROM invitations`)
	execPreset(t, owner, `ALTER TABLE audit_events DROP CONSTRAINT reject_access_grant`)
	execPreset(t, runtime, provision+ordinary+access)
	requirePreset(t, runtime, "activation grants lost creator, exact roles or correlation", `SELECT i.roles=array_agg(a.role_id ORDER BY a.role_id COLLATE "C")
		AND bool_and(e.actor_id=created.actor_id AND e.reason=created.reason AND e.actor_source='web' AND a.revoked_at IS NULL)
		FROM invitations i JOIN audit_events created ON created.invitation_id=i.id AND created.operation='invitation.created'
		JOIN audit_events used ON used.invitation_id=i.id AND used.operation='invitation.used'
		JOIN role_assignments a ON a.user_id=i.user_id JOIN audit_events e ON e.role_assignment_id=a.id
		AND e.correlation_id=used.correlation_id AND e.operation='role.granted' GROUP BY i.roles`)
	execPreset(t, owner, `ALTER TABLE users DISABLE TRIGGER rbac_guard_last_full`)
	if err := migrations.CheckRoleSchema(t.Context(), pool); err == nil {
		t.Fatal("runtime accepted an unprotected account lifecycle")
	}
}
