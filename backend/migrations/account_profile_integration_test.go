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
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	execPreset(t, runtime, `INSERT INTO users(email,login_name,display_name) VALUES ('old@example.invalid','legacy','Legacy');
		INSERT INTO account_profiles(user_id,bio,avatar_style) SELECT id,'','default' FROM users;
		UPDATE account_profiles SET college='院',major='专业',class_name='班';
		UPDATE users SET email='new@example.invalid'`)
	requirePreset(t, runtime, "runtime could not save the profile", `SELECT email='new@example.invalid' AND college='院'
		AND major='专业' AND class_name='班' FROM account_profiles p JOIN users u ON u.id=p.user_id`)
	execPreset(t, owner, `REVOKE UPDATE ON users FROM `+role+`; GRANT UPDATE(display_name,updated_at) ON users TO `+role)
	if err := migrations.CheckAccountProfileSchema(t.Context(), pool); err == nil {
		t.Fatal("API accepted a runtime login that cannot update the email address")
	}
}
