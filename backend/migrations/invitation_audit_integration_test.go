//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

func TestD3UpgradeGrantsOnlyTheTwelveGlobalPermissions(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 5); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	ctx := t.Context()
	if _, err := c.Exec(ctx, `INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at)
		VALUES(decode(repeat('30',32),'hex'),'legacy@example.invalid','legacy','Fixture',now()+interval '1 day')`); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, latestMigration)
	var access, member, activity string
	var exact bool
	err := c.QueryRow(ctx, `SELECT
		string_agg(permission_id, ',' ORDER BY permission_id COLLATE "C") FILTER (WHERE role_id='access_admin'),
		string_agg(permission_id, ',' ORDER BY permission_id COLLATE "C") FILTER (WHERE role_id='membership_admin'),
		string_agg(permission_id, ',' ORDER BY permission_id COLLATE "C") FILTER (WHERE role_id='activity_admin'),
		count(*)=17 AND (SELECT count(*) FROM permissions)=17 AND (SELECT count(*) FROM roles)=3
		AND NOT EXISTS (SELECT FROM role_assignments) AND NOT EXISTS (SELECT FROM audit_events)
		FROM role_permissions`).Scan(&access, &member, &activity, &exact)
	if err != nil || !exact || access != "audit.rbac.read,rbac.assignment.grant,rbac.assignment.read,rbac.assignment.revoke,rbac.catalog.read" ||
		member != "audit.membership.read,department.assignment.manage,invitation.create,invitation.read,invitation.revoke,membership.read,membership.status.manage" ||
		activity != "activity.attendance.manage,activity.audit.read,activity.manage,activity.publish,activity.registration.manage" {
		t.Fatalf("unexpected role matrix or synthetic history: %q %q %q %v: %v", access, member, activity, exact, err)
	}
	for _, permission := range strings.Split(access+","+member, ",") {
		assertPostgresCode(t, c, "23514", `UPDATE role_permissions SET role_id=CASE role_id
			WHEN 'access_admin' THEN 'membership_admin' ELSE 'access_admin' END WHERE permission_id=$1`, permission)
	}
	assertPostgresCode(t, c, "23514", `INSERT INTO permissions VALUES ('invitation.delete')`)
	for version := latestMigration - 1; version >= 5; version-- {
		if err := migrations.Down(dsn); err != nil {
			t.Fatal(err)
		}
		assertMigrationVersion(t, c, version)
	}
	var preserved bool
	err = c.QueryRow(ctx, `SELECT (SELECT count(*) FROM permissions)=7 AND active_slot AND token_digest=decode(repeat('30',32),'hex')
		FROM invitations WHERE login_name='legacy'`).Scan(&preserved)
	if err != nil || !preserved {
		t.Fatalf("rollback did not preserve D3 invitation and directory: %v", err)
	}
}

func TestInvitationAuditUpgradeAndDowngradeWithLiveData(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 6); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	ctx := t.Context()
	_, err := c.Exec(ctx, `INSERT INTO users(email,login_name,display_name) VALUES ('actor@example.invalid','actor','Fixture');
		INSERT INTO sessions(user_id,session_digest,expires_at) SELECT id,decode(repeat('31',32),'hex'),now()+interval '1 day' FROM users;
		SELECT set_config('xca.reason','historical ticket 123456',true);
		INSERT INTO memberships(user_id,status) SELECT id,'pending' FROM users;
		INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at)
		VALUES(decode(repeat('32',32),'hex'),'legacy@example.invalid','legacy','Fixture',now()+interval '1 day')`)
	if err != nil {
		t.Fatal(err)
	}
	target := strings.Repeat("c", 64)
	if _, err = c.Exec(ctx, insertStepUp, "33", "membership_status", target); err != nil {
		t.Fatal(err)
	}
	before := invitationSnapshot(t, c)
	if err = migrations.MigrateTo(dsn, 7); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 7)
	if invitationSnapshot(t, c) != before {
		t.Fatal("upgrade changed the legacy invitation, proof or immutable audit history")
	}
	for i, purpose := range []string{"invitation_create", "invitation_revoke"} {
		key := []string{"34", "35"}[i]
		assertPostgresCode(t, c, "23514", insertStepUp, key, purpose, nil)
		assertPostgresCode(t, c, "23514", insertStepUp, key, purpose, strings.ToUpper(target))
		if _, err = c.Exec(ctx, insertStepUp, key, purpose, target); err != nil {
			t.Fatal(err)
		}
	}
	_, err = c.Exec(ctx, `SELECT set_config('xca.actor_id',id::text,true), set_config('xca.reason','new intake',true) FROM users;
		INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at,request_id)
		VALUES(decode(repeat('36',32),'hex'),'person@example.invalid','person','Fixture',now()+interval '1 day',gen_random_uuid());
		UPDATE memberships SET status='active', joined_at=now()`)
	if err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, c, "23505", `INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at,request_id)
		SELECT decode(repeat('37',32),'hex'),'other@example.invalid','other','Fixture',now()+interval '1 day',request_id
		FROM invitations WHERE login_name='person'`)
	_, err = c.Exec(ctx, `SELECT set_config('xca.operator','test operator',true), set_config('xca.reason','cancel intake',true);
		UPDATE invitations SET revoked_at=now(),active_slot=false WHERE login_name='legacy';
		INSERT INTO users(email,login_name,display_name) VALUES ('person@example.invalid','person','Fixture');
		UPDATE invitations i SET used_at=now(),active_slot=false,user_id=u.id FROM users u
		WHERE i.login_name='person' AND i.login_name=u.login_name;
		UPDATE invitations SET used_at=used_at,revoked_at=revoked_at`)
	if err != nil {
		t.Fatal(err)
	}
	assertInvitationAudit(t, c)
	assertPostgresCode(t, c, "23514", `UPDATE invitations SET revoked_at=NULL WHERE login_name='legacy'`)
	assertPostgresCode(t, c, "23514", `UPDATE invitations SET used_at=NULL,user_id=NULL WHERE login_name='person'`)
	atRollback := invitationSnapshot(t, c)
	if err = migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 6)
	if invitationSnapshot(t, c) != atRollback {
		t.Fatal("rollback altered an invitation, membership proof or non-invitation audit record")
	}
	assertPostgresCode(t, c, "23514", `DELETE FROM audit_events`)
	assertPostgresCode(t, c, "23514", insertStepUp, "34", "invitation_create", target)
	assertPostgresCode(t, c, "23514", `INSERT INTO permissions VALUES ('invitation.read')`)
	var restored bool
	err = c.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_events)=2 AND (SELECT count(*) FROM passkey_step_up)=1
		AND NOT EXISTS (SELECT FROM information_schema.columns WHERE table_schema=current_schema()
		AND (table_name,column_name) IN (('audit_events','invitation_id'),('invitations','request_id')))`).Scan(&restored)
	if err != nil || !restored {
		t.Fatalf("rollback did not restore the v6 schema and proof set: %v", err)
	}
	if err = migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	if err = c.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM audit_events WHERE invitation_id IS NOT NULL)`).Scan(&restored); err != nil || !restored {
		t.Fatalf("upgrade synthesized missing invitation history: %v", err)
	}
}

func invitationSnapshot(t *testing.T, c *pgx.Conn) string {
	t.Helper()
	var data string
	err := c.QueryRow(t.Context(), `SELECT jsonb_build_array(
		(SELECT jsonb_agg(to_jsonb(i)-'request_id' ORDER BY id) FROM invitations i),
		(SELECT jsonb_agg(to_jsonb(e)-'invitation_id' ORDER BY id) FROM audit_events e WHERE target_type<>'invitation'),
		(SELECT jsonb_agg(to_jsonb(p) ORDER BY flow_id) FROM passkey_step_up p WHERE purpose='membership_status'))::text`).Scan(&data)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertInvitationAudit(t *testing.T, c *pgx.Conn) {
	t.Helper()
	var correct bool
	err := c.QueryRow(t.Context(), `SELECT count(*)=3 AND bool_and(domain='membership' AND target_type='invitation'
		AND upstream_event_id IS NULL AND to_jsonb(e)::text NOT LIKE '%@example.invalid%')
		AND count(*) FILTER (WHERE operation='invitation.created' AND actor_source='web' AND actor_id=u.id
			AND target_user_id IS NULL AND operator IS NULL AND reason='new intake' AND i.login_name='person'
			AND before_state IS NULL AND after_state='active' AND correlation_id<>i.request_id)=1
		AND count(*) FILTER (WHERE operation='invitation.used' AND actor_source='web' AND actor_id=i.user_id
			AND target_user_id=i.user_id AND operator IS NULL AND reason IS NULL AND i.login_name='person'
			AND before_state='active' AND after_state='used')=1
		AND count(*) FILTER (WHERE operation='invitation.revoked' AND actor_source='cli' AND actor_id IS NULL
			AND target_user_id IS NULL AND operator='test operator' AND reason='cancel intake' AND i.login_name='legacy'
			AND before_state='active' AND after_state='revoked')=1
		FROM audit_events e JOIN invitations i ON e.invitation_id=i.id CROSS JOIN users u WHERE u.login_name='actor'`).Scan(&correct)
	if err != nil || !correct {
		t.Fatalf("invitation audit did not preserve source, target, state or privacy: %v", err)
	}
}

func TestSensitiveAuditTextRollsBackTheEntireStatement(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	for _, input := range []string{"reply to person@example.invalid", strings.Repeat("A", 43), "code 123456", "Cookie: private",
		"Authorization: private", "xca_session_dev=private", "step_up_id: private", "Token = private", "otp=private", "password:private", "line\nbreak"} {
		for _, operator := range []bool{true, false} {
			assertPostgresCode(t, c, "23514", `WITH attribution AS (
				SELECT set_config('xca.operator',CASE WHEN $2 THEN $1::text ELSE 'test operator' END,true),
				set_config('xca.reason',CASE WHEN $2 THEN 'approved' ELSE $1::text END,true))
				INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at)
				SELECT decode(repeat('38',32),'hex'),'private@example.invalid','private','Fixture',now()+interval '1 day'
				FROM attribution`, input, operator)
		}
	}
	var clean bool
	err := c.QueryRow(t.Context(), `SELECT NOT EXISTS (SELECT FROM invitations) AND NOT EXISTS (SELECT FROM audit_events)`).Scan(&clean)
	if err != nil || !clean {
		t.Fatalf("sensitive audit text or unaudited invitation persisted: %v", err)
	}
}
