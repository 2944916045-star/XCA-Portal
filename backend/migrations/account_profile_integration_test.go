//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAccountProfileMigration(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 12); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, `INSERT INTO users(email,login_name,display_name) VALUES
		('old@example.invalid','legacy','Legacy'), ('other@example.invalid','other','Other');
		INSERT INTO account_profiles(user_id,bio,avatar_style,version)
			SELECT id,'legacy bio','ocean',7 FROM users WHERE login_name='legacy';
		INSERT INTO email_challenges(flow_id,email,user_id,otp_digest,key_version,expires_at,reauth_request)
			SELECT flow,email,id,decode(repeat('ab',32),'hex'),1,now()+interval '10 minutes',binding
			FROM users CROSS JOIN (VALUES ('login',NULL),('reauth',decode(repeat('cd',32),'hex'))) AS flows(flow,binding)
			WHERE login_name='other'`)
	if err := migrations.MigrateTo(dsn, 13); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 13)
	requirePreset(t, c, "upgrade changed a profile or inferred education", `SELECT count(*)=1 AND bool_and(
		college='' AND major='' AND class_name='' AND bio='legacy bio' AND avatar_style='ocean' AND version=7
		AND email='old@example.invalid') FROM account_profiles p JOIN users u ON u.id=p.user_id`)
	requirePreset(t, c, "upgrade repurposed an existing challenge", `SELECT count(*)=2 AND bool_and(profile_request IS NULL)
		FROM email_challenges`)
	for _, update := range []string{
		`college='院'`, `major='专业'`, `college=repeat('院',65),major='专业'`,
		`college='院',major=repeat('专',65)`, `class_name=repeat('班',65)`,
	} {
		assertPostgresCode(t, c, "23514", `UPDATE account_profiles SET `+update)
	}
	execPreset(t, c, `INSERT INTO email_challenges(flow_id,email,user_id,otp_digest,key_version,expires_at,delivered_at,profile_request)
		SELECT 'profile','new@example.invalid',id,decode(repeat('ef',32),'hex'),1,now()+interval '10 minutes',now(),
			decode(repeat('12',32),'hex') FROM users WHERE login_name='legacy'`)
	for _, update := range []string{
		`profile_request=decode(repeat('ab',31),'hex')`, `profile_request=decode(repeat('ab',33),'hex')`,
		`reauth_request=otp_digest`, `user_id=NULL`,
	} {
		assertPostgresCode(t, c, "23514", `UPDATE email_challenges SET `+update+` WHERE flow_id='profile'`)
	}

	refuseDown := func() {
		t.Helper()
		if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "require migration 000013") || strings.Contains(err.Error(), dsn) {
			t.Fatalf("missing safe profile rollback diagnostic: %v", err)
		}
		assertMigrationVersion(t, c, 13)
		requirePreset(t, c, "refused rollback discarded a profile code", `SELECT profile_request=decode(repeat('12',32),'hex')
			AND used_at IS NULL FROM email_challenges WHERE flow_id='profile'`)
	}
	execPreset(t, c, `UPDATE account_profiles SET class_name=repeat('班',64)`)
	refuseDown()
	requirePreset(t, c, "rollback truncated the class", `SELECT class_name=repeat('班',64) FROM account_profiles`)
	execPreset(t, c, `UPDATE account_profiles SET class_name='',college=repeat('院',64),major=repeat('专',64)`)
	refuseDown()
	requirePreset(t, c, "rollback truncated the education pair", `SELECT college=repeat('院',64) AND major=repeat('专',64) FROM account_profiles`)
	execPreset(t, c, `UPDATE account_profiles SET college='',major='';
		UPDATE users SET email='new@example.invalid' WHERE login_name='legacy'`)
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 12)
	requirePreset(t, c, "rollback changed the login address or existing profile", `SELECT email='new@example.invalid'
		AND bio='legacy bio' AND avatar_style='ocean' AND version=7 FROM account_profiles p JOIN users u ON u.id=p.user_id`)
	requirePreset(t, c, "rollback exposed a profile code to login or discarded another purpose", `SELECT count(*)=2
		AND count(*) FILTER (WHERE flow_id='login' AND reauth_request IS NULL)=1
		AND count(*) FILTER (WHERE flow_id='reauth' AND reauth_request=decode(repeat('cd',32),'hex'))=1 FROM email_challenges`)
}

func TestProfileSetupMigrationPreservesExistingMembersAndBlocksDataLoss(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 15); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, presetApprover+approveMember+memberPreset)
	execPreset(t, c, consumePreset+approveMember+activatePreset+assignPreset)
	execPreset(t, c, `INSERT INTO account_profiles(user_id,bio,avatar_style,version,college,major)
		SELECT id,'legacy bio','ocean',7,'院','专业' FROM users WHERE login_name='new-member'`)
	if err := migrations.MigrateTo(dsn, 16); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 16)
	requirePreset(t, c, "upgrade enrolled existing members or inferred a real name", `SELECT
		count(*)=2 AND bool_and(m.status='active' AND NOT u.profile_setup_pending)
		AND count(p.user_id)=1 AND count(*) FILTER (WHERE u.login_name='new-member' AND u.display_name='Member'
			AND p.real_name='' AND p.bio='legacy bio' AND p.version=7 AND p.college='院' AND p.major='专业')=1
		FROM users u JOIN memberships m ON m.user_id=u.id LEFT JOIN account_profiles p ON p.user_id=u.id`)
	for _, invalid := range []string{" Name", "Name\u3000", "\u00a0Name", "A\tB", "A\u009fB", strings.Repeat("名", 65)} {
		assertPostgresCode(t, c, "23514", `UPDATE account_profiles SET real_name=$1`, invalid)
	}
	refuseDown := func() {
		t.Helper()
		if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "require migration 000016") || strings.Contains(err.Error(), dsn) {
			t.Fatalf("missing safe profile setup rollback diagnostic: %v", err)
		}
		assertMigrationVersion(t, c, 16)
	}
	execPreset(t, c, `UPDATE users SET profile_setup_pending=true WHERE login_name='new-member';
		UPDATE memberships SET status='suspended' WHERE user_id=(SELECT id FROM users WHERE login_name='new-member')`)
	refuseDown()
	requirePreset(t, c, "rollback lost suspended member setup", `SELECT profile_setup_pending FROM users WHERE login_name='new-member'`)
	execPreset(t, c, `UPDATE users SET profile_setup_pending=false; UPDATE account_profiles SET real_name=repeat(U&'\+020000',64)`)
	refuseDown()
	requirePreset(t, c, "rollback truncated the private name", `SELECT real_name=repeat(U&'\+020000',64) FROM account_profiles`)
	execPreset(t, c, `UPDATE account_profiles SET real_name=''`)
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 15)
	requirePreset(t, c, "rollback changed the existing public identity or profile", `SELECT u.display_name='Member'
		AND p.version=7 AND p.bio='legacy bio' AND p.college='院' AND p.major='专业'
		FROM users u JOIN account_profiles p ON p.user_id=u.id WHERE u.login_name='new-member'`)
}

func TestAccountProfileRuntimeAccess(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 12); err != nil {
		t.Fatal(err)
	}
	owner := connect(t, dsn)
	runtime, role := isolatedLogin(t, owner, "_app")
	execPreset(t, owner, `GRANT SELECT,INSERT,UPDATE,DELETE ON users,account_profiles,email_challenges TO `+role)
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("cannot parse isolated test configuration")
	}
	cfg.ConnConfig = runtime.Config()
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("cannot create isolated runtime pool")
	}
	defer pool.Close()
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err == nil {
		t.Fatal("API accepted a database without profile code isolation")
	}
	if err := migrations.MigrateTo(dsn, 15); err != nil {
		t.Fatal(err)
	}
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err == nil {
		t.Fatal("API accepted a database without profile setup storage")
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	execPreset(t, runtime, `INSERT INTO users(email,login_name,display_name,profile_setup_pending) VALUES ('old@example.invalid','legacy','Legacy',true);
		INSERT INTO account_profiles(user_id,bio,avatar_style) SELECT id,'','default' FROM users;
		UPDATE account_profiles SET college='院',major='专业',class_name='班',real_name='Private';
		UPDATE users SET email='new@example.invalid',login_name='updated',profile_setup_pending=false`)
	requirePreset(t, runtime, "runtime could not save the profile", `SELECT email='new@example.invalid' AND college='院'
		AND major='专业' AND class_name='班' AND real_name='Private' AND login_name='updated' AND NOT profile_setup_pending
		FROM account_profiles p JOIN users u ON u.id=p.user_id`)
	execPreset(t, owner, `REVOKE UPDATE ON users FROM `+role+`; GRANT UPDATE(display_name,updated_at,login_name,email) ON users TO `+role)
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err == nil {
		t.Fatal("API accepted a runtime login that cannot finish setup")
	}
	execPreset(t, owner, `GRANT UPDATE(profile_setup_pending) ON users TO `+role+`; REVOKE UPDATE(email) ON users FROM `+role)
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err == nil {
		t.Fatal("API accepted a runtime login that cannot update the email address")
	}
}
