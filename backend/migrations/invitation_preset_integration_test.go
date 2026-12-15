//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func execPreset(t *testing.T, c *pgx.Conn, sql string) {
	t.Helper()
	if _, err := c.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func requirePreset(t *testing.T, c *pgx.Conn, message, sql string) {
	t.Helper()
	var ok bool
	if err := c.QueryRow(t.Context(), sql).Scan(&ok); err != nil || !ok {
		t.Fatalf("%s: %v", message, err)
	}
}

func TestInvitationPresetsPreserveV10HistoryAndRuntimeAccess(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 10); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	runtime, app := isolatedLogin(t, c, "_app")
	reader, readOnly := isolatedLogin(t, c, "_reader")
	execPreset(t, c, `GRANT SELECT,INSERT,UPDATE,DELETE ON invitations TO `+app+`;
		GRANT SELECT,INSERT ON users TO `+app+`;
		GRANT SELECT,UPDATE(email) ON invitations TO `+readOnly+`;
		INSERT INTO users(email,login_name,display_name) VALUES ('used@example.invalid','used','Used');
		INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at,request_id) VALUES
			(decode(repeat('01',32),'hex'),'used@example.invalid','used','Used',now()+interval '1 day',gen_random_uuid()),
			(decode(repeat('02',32),'hex'),'open@example.invalid','open','Open',now()+interval '1 day',NULL),
			(decode(repeat('03',32),'hex'),'revoked@example.invalid','revoked','Revoked',now()+interval '1 day',gen_random_uuid());
		UPDATE invitations SET used_at=now(),active_slot=false,user_id=(SELECT id FROM users) WHERE login_name='used';
		UPDATE invitations SET revoked_at=now(),active_slot=false WHERE login_name='revoked'`)
	snapshot := func() string {
		t.Helper()
		var data string
		err := c.QueryRow(t.Context(), `SELECT jsonb_build_array(
			(SELECT jsonb_agg(to_jsonb(i)-ARRAY['account_type','department_slugs','approval_assignment_id'] ORDER BY id) FROM invitations i),
			(SELECT jsonb_agg(e ORDER BY id) FROM audit_events e))::text`).Scan(&data)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := snapshot()
	if err := migrations.MigrateTo(dsn, 11); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 11)
	requirePreset(t, reader, "historical invitation acquired an approval or reader gained writes", `SELECT
		bool_and(account_type='portal' AND department_slugs='{}' AND approval_assignment_id IS NULL)
		AND NOT has_table_privilege('invitations','INSERT,DELETE') AND NOT has_any_column_privilege('invitations','UPDATE') FROM invitations`)
	requirePreset(t, c, "upgrade created memberships or grants", `SELECT NOT EXISTS (SELECT FROM memberships)
		AND NOT EXISTS (SELECT FROM role_assignments) AND NOT EXISTS (SELECT FROM membership_status_history)`)
	if snapshot() != before {
		t.Fatal("upgrade changed a v10 invitation or audit event")
	}
	execPreset(t, runtime, `SELECT id FROM invitations FOR UPDATE;
		INSERT INTO users(email,login_name,display_name) SELECT email,login_name,display_name FROM invitations WHERE active_slot;
		UPDATE invitations i SET used_at=now(),active_slot=false,user_id=u.id FROM users u
		WHERE i.login_name='open' AND u.login_name=i.login_name`)
	requirePreset(t, c, "legacy activation no longer works without membership", `SELECT i.used_at IS NOT NULL
		AND NOT EXISTS (SELECT FROM memberships) AND NOT EXISTS (SELECT FROM role_assignments)
		FROM invitations i JOIN audit_events e ON e.invitation_id=i.id AND e.operation='invitation.used'
		WHERE i.login_name='open' AND e.actor_id=i.user_id`)
	before = snapshot()
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 10)
	if snapshot() != before {
		t.Fatal("rollback changed an invitation or its audit history")
	}
	execPreset(t, runtime, `INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at)
		VALUES(decode(repeat('04',32),'hex'),'old@example.invalid','old','Old',now()+interval '1 day');
		SELECT id FROM invitations WHERE active_slot FOR UPDATE;
		UPDATE invitations SET revoked_at=now(),active_slot=false WHERE active_slot`)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	requirePreset(t, reader, "v10 write did not round-trip as a portal invitation", `SELECT account_type='portal'
		AND revoked_at IS NOT NULL AND department_slugs='{}' AND approval_assignment_id IS NULL FROM invitations WHERE login_name='old'`)
}

const approveMember = `SELECT set_config('xca.actor_id',id::text,true),set_config('xca.reason','approved intake',true)
	FROM users WHERE login_name='approver';`

const grantApprover = `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
	SELECT id,'membership_admin','global','cli','ops','approve invitations' FROM users WHERE login_name='approver';`

const presetApprover = `INSERT INTO users(email,login_name,display_name) VALUES ('approver@example.invalid','approver','Approver');
	INSERT INTO memberships(user_id,status,joined_at) SELECT id,'active',now() FROM users;` + grantApprover

const invitePreset = `INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at,account_type,department_slugs,request_id,approval_assignment_id)
	VALUES(decode(repeat('42',32),'hex'),'member@example.invalid','new-member','Member',now()+interval '1 day',`

const memberPreset = invitePreset + `'member','{ai,events,hardware,networks}',gen_random_uuid(),NULL);`

const consumePreset = `INSERT INTO users(email,login_name,display_name) SELECT email,login_name,display_name FROM invitations;
	UPDATE invitations SET used_at=statement_timestamp(),active_slot=false,user_id=(SELECT id FROM users WHERE login_name='new-member');`

const activatePreset = `INSERT INTO memberships(user_id,status) SELECT user_id,'pending' FROM invitations;
	INSERT INTO membership_status_history(user_id,status) SELECT user_id,'pending' FROM invitations;
	UPDATE memberships SET status='active',joined_at=clock_timestamp() WHERE status='pending';
	INSERT INTO membership_status_history(user_id,previous_status,status) SELECT user_id,'pending','active' FROM invitations;`

const assignPreset = `INSERT INTO membership_departments(user_id,department_slug) SELECT user_id,unnest(department_slugs) FROM invitations;`

func TestInvitationPresetsRejectUnauthorizedOrMutableApprovals(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, presetApprover)
	for _, values := range []string{
		`'admin','{}',gen_random_uuid(),NULL`, `'portal','{ai}',gen_random_uuid(),NULL`,
		`'portal','{}',gen_random_uuid(),(SELECT id FROM role_assignments)`, `'member','{}',NULL,NULL`,
		`'member','{}',gen_random_uuid(),(SELECT id FROM role_assignments)`, `'member','{other}',gen_random_uuid(),NULL`,
		`'member','{events,ai}',gen_random_uuid(),NULL`, `'member','{ai,ai}',gen_random_uuid(),NULL`,
		`'member','{NULL}',gen_random_uuid(),NULL`, `'member','{{ai,events}}',gen_random_uuid(),NULL`,
		`'member','[0:0]={ai}',gen_random_uuid(),NULL`, `'member','{ai,events,hardware,networks,other}',gen_random_uuid(),NULL`,
	} {
		assertPostgresCode(t, c, "23514", approveMember+invitePreset+values+`)`)
	}
	for _, setup := range []string{
		``, `SELECT set_config('xca.operator','ops',true),set_config('xca.reason','approved intake',true);`,
		approveMember + `SELECT set_config('xca.operator','ops',true);`, approveMember + `SELECT set_config('xca.reason',' ',true);`,
		`UPDATE users SET status='disabled';` + approveMember,
		`UPDATE memberships SET status='suspended';` + approveMember,
		`DELETE FROM role_permissions WHERE permission_id='membership.status.manage';` + approveMember,
		`DELETE FROM role_permissions WHERE permission_id='department.assignment.manage';` + approveMember,
		`DELETE FROM role_permissions WHERE permission_id='invitation.create';` + approveMember,
		`DELETE FROM departments WHERE slug='hardware';` + approveMember,
	} {
		assertPostgresCode(t, c, "23514", setup+memberPreset)
	}
	requirePreset(t, c, "failed approvals persisted", `SELECT NOT EXISTS (SELECT FROM invitations)
		AND NOT EXISTS (SELECT FROM audit_events WHERE operation='invitation.created')`)
	execPreset(t, c, `BEGIN; DELETE FROM role_permissions WHERE permission_id='department.assignment.manage';`+
		approveMember+invitePreset+`'member','{}',gen_random_uuid(),NULL); SET CONSTRAINTS ALL IMMEDIATE; ROLLBACK;`)
	execPreset(t, c, approveMember+memberPreset)
	for _, change := range []string{
		`DELETE FROM departments WHERE slug='events';`,
		`DELETE FROM role_permissions WHERE permission_id='membership.status.manage';`,
		`DELETE FROM role_permissions WHERE permission_id='department.assignment.manage';`,
		`UPDATE users SET status='disabled' WHERE login_name='approver';`,
	} {
		assertPostgresCode(t, c, "23514", change+consumePreset+approveMember+activatePreset+assignPreset)
	}
	for _, set := range []string{
		`account_type='portal',department_slugs='{}',approval_assignment_id=NULL`, `department_slugs='{ai}'`,
		`approval_assignment_id=gen_random_uuid()`, `request_id=gen_random_uuid()`, `email='other@example.invalid'`,
		`login_name='changed'`, `display_name='Changed'`, `token_digest=decode(repeat('31',32),'hex')`,
	} {
		assertPostgresCode(t, c, "23514", `UPDATE invitations SET `+set)
	}
	execPreset(t, c, `UPDATE role_assignments SET revoked_at=clock_timestamp(),revoke_operator='ops',revoke_reason='rotation',revoke_source='cli'`)
	assertPostgresCode(t, c, "23514", `UPDATE role_assignments SET revoked_at=NULL,revoke_operator=NULL,revoke_reason=NULL,revoke_source=NULL`)
	execPreset(t, c, grantApprover)
	assertPostgresCode(t, c, "23514", consumePreset+approveMember+activatePreset+assignPreset)
	requirePreset(t, c, "regrant replaced an original approval", `SELECT i.active_slot AND a.revoked_at IS NOT NULL
		AND NOT EXISTS (SELECT FROM users WHERE login_name='new-member')
		FROM invitations i JOIN role_assignments a ON a.id=i.approval_assignment_id`)
	execPreset(t, c, `UPDATE invitations SET created_at=now()-interval '2 days',expires_at=now()-interval '1 day';
		UPDATE invitations SET active_slot=false WHERE expires_at<=now()`)
	if err := migrations.MigrateTo(dsn, 11); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 11)
	if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "member invitations require migration 000011") || strings.Contains(err.Error(), dsn) {
		t.Fatalf("expected clean refusal to drop expired approval history, got %v", err)
	}
	assertMigrationVersion(t, c, 11)
	requirePreset(t, c, "rollback lost approval history", `SELECT NOT i.active_slot AND a.revoked_at IS NOT NULL
		AND e.actor_id=a.user_id AND e.reason='approved intake' FROM invitations i JOIN role_assignments a ON a.id=i.approval_assignment_id
		JOIN audit_events e ON e.invitation_id=i.id AND e.operation='invitation.created'`)
}

func TestInvitationPresetRuntimeAndDeferredActivation(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	runtime := migrateWithRuntimeLogin(t, owner, dsn)
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("cannot parse isolated test configuration")
	}
	cfg.ConnConfig = runtime.Config()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot create restricted runtime pool")
	}
	defer pool.Close()
	if err := migrations.CheckInvitationSchema(ctx, pool); err != nil {
		t.Fatalf("runtime verification failed: %v", err)
	}
	requirePreset(t, runtime, "unexpected runtime invitation privileges", `SELECT
		has_table_privilege('invitations','SELECT') AND has_table_privilege('invitations','INSERT')
		AND NOT has_table_privilege('invitations','UPDATE,DELETE,TRIGGER,TRUNCATE,REFERENCES')
		AND has_table_privilege('audit_events','SELECT') AND NOT has_table_privilege('audit_events','INSERT,UPDATE,DELETE,TRIGGER,TRUNCATE,REFERENCES')
		AND NOT has_function_privilege('invitation_guard_preset()', 'EXECUTE')
		AND NOT has_function_privilege('invitation_require_membership()', 'EXECUTE')`)
	execPreset(t, owner, presetApprover)
	execPreset(t, runtime, `CREATE TEMP TABLE role_assignments(id int);`+approveMember+memberPreset+`DROP TABLE pg_temp.role_assignments`)
	requirePreset(t, runtime, "issuer or grant not captured", `SELECT i.approval_assignment_id=a.id AND e.actor_id=a.user_id
		AND e.actor_source='web' AND e.reason='approved intake' FROM invitations i JOIN audit_events e ON e.invitation_id=i.id
		CROSS JOIN role_assignments a WHERE e.operation='invitation.created'`)
	for _, sql := range []string{`UPDATE invitations SET email='other@example.invalid'`, `UPDATE invitations SET department_slugs='{}'`,
		`UPDATE invitations SET approval_assignment_id=NULL`, `UPDATE invitations SET token_digest=NULL`,
		`UPDATE invitations SET expires_at=now()`, `DELETE FROM invitations`, `ALTER TABLE invitations DISABLE TRIGGER invitation_guard_preset`} {
		assertPostgresCode(t, runtime, "42501", sql)
	}
	for _, partial := range []string{
		consumePreset, consumePreset + approveMember + activatePreset, consumePreset + activatePreset + assignPreset,
		consumePreset + approveMember + `SELECT set_config('xca.correlation_id',gen_random_uuid()::text,true);` + activatePreset + assignPreset,
		consumePreset + approveMember + `SELECT set_config('xca.reason','different reason',true);` + activatePreset + assignPreset,
	} {
		assertPostgresCode(t, runtime, "23514", partial)
		requirePreset(t, runtime, "incomplete activation was not atomic", `SELECT active_slot AND used_at IS NULL AND user_id IS NULL
			AND NOT EXISTS (SELECT FROM users WHERE login_name='new-member') AND NOT EXISTS (SELECT FROM membership_departments)
			AND NOT EXISTS (SELECT FROM audit_events WHERE operation='invitation.used') FROM invitations`)
	}
	execPreset(t, runtime, consumePreset+approveMember+activatePreset+assignPreset)
	requirePreset(t, runtime, "full activation lost membership, department or audit linkage", `SELECT
		m.status='active' AND m.version=6 AND m.joined_at IS NOT NULL AND NOT i.active_slot AND i.used_at IS NOT NULL
		AND NOT EXISTS (SELECT FROM role_assignments WHERE user_id=i.user_id)
		AND (SELECT count(*) FROM membership_departments WHERE user_id=i.user_id AND ended_at IS NULL)=4
		AND (SELECT count(*) FROM audit_events WHERE correlation_id=e.correlation_id AND target_user_id=i.user_id
			AND actor_id=a.user_id AND actor_source='web' AND reason='approved intake')=6
		FROM invitations i JOIN memberships m USING (user_id) JOIN role_assignments a ON a.id=i.approval_assignment_id
		JOIN audit_events e ON e.invitation_id=i.id AND e.operation='invitation.used' AND e.actor_id=i.user_id`)
	execPreset(t, owner, `ALTER TABLE invitations DISABLE TRIGGER invitation_require_membership`)
	if err := migrations.CheckInvitationSchema(ctx, pool); err == nil {
		t.Fatal("runtime accepted missing activation protection")
	}
}
