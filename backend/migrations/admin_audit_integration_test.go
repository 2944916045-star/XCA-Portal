//go:build integration

package migrations_test

import (
	"context"
	"crypto/rand"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

const insertStepUp = `INSERT INTO passkey_step_up(flow_id,user_id,session_id,purpose,rp_id,origin,session_data,operation_target,verified_by_otp,expires_at)
	SELECT decode(repeat($1::text,32),'hex'),user_id,id,$2,'localhost','http://localhost:4102','{}',$3,true,now()+interval '1 hour' FROM sessions`

func TestAdminAuditMigrationPreservesHistory(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 5); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	ctx := t.Context()
	_, err := c.Exec(ctx, `INSERT INTO users(email,login_name,display_name) VALUES ('legacy@example.invalid','legacy','Fixture');
		INSERT INTO sessions(user_id,session_digest,expires_at) SELECT id,decode(repeat('12',32),'hex'),now()+interval '1 hour' FROM users;
		INSERT INTO account_profiles(user_id,bio,avatar_style,version) SELECT id,'legacy bio','ocean',3 FROM users;
		INSERT INTO memberships(user_id,status,joined_at) SELECT id,'active',now() FROM users;
		INSERT INTO membership_status_history(user_id,previous_status,status) SELECT id,'pending','active' FROM users;
		INSERT INTO membership_departments(user_id,department_slug,assigned_at,ended_at) SELECT id,'hardware',now()-interval '2 days',now()-interval '1 day' FROM users;
		INSERT INTO membership_departments(user_id,department_slug) SELECT id,'ai' FROM users;
		INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason,granted_at,revoked_at,revoke_source,revoke_operator,revoke_reason)
			SELECT id,'membership_admin','global','cli','old operator','original grant',now()-interval '2 days',now()-interval '1 day','cli','old operator','original end' FROM users;
		INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
			SELECT id,'membership_admin','global','cli','current operator','current grant' FROM users;`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Exec(ctx, insertStepUp, "a1", "rbac_grant", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	before := legacySnapshot(t, c)
	if err = migrations.MigrateTo(dsn, 6); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 6)
	var version, eventCount int
	if err = c.QueryRow(ctx, `SELECT version,(SELECT count(*) FROM audit_events) FROM memberships`).Scan(&version, &eventCount); err != nil || version != 1 || eventCount != 0 {
		t.Fatalf("upgrade: membership version=%d backfilled events=%d: %v", version, eventCount, err)
	}
	if legacySnapshot(t, c) != before {
		t.Fatal("upgrade changed pre-D4 identity, membership, department, role or proof data")
	}
	assertPostgresCode(t, c, "23514", insertStepUp, "b1", "membership_status", nil)
	const target = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err = c.Exec(ctx, insertStepUp, "b1", "membership_status", target); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Exec(ctx, `UPDATE memberships SET status='suspended'`); err != nil {
		t.Fatal(err)
	}
	var revoked bool
	if err = c.QueryRow(ctx, `SELECT EXISTS (SELECT FROM role_assignments WHERE revoke_source='membership_lifecycle' AND revoked_at IS NOT NULL)`).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("D3 membership lifecycle revocation missing: %v", err)
	}
	atRollback := legacySnapshot(t, c)
	if err = migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 5)
	if legacySnapshot(t, c) != atRollback {
		t.Fatal("rollback changed historical D1–D3 rows, including revocation recorded under D4")
	}
	var d4Removed bool
	err = c.QueryRow(ctx, `SELECT to_regclass('audit_events') IS NULL
		AND NOT EXISTS (SELECT FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='memberships' AND column_name='version')
		AND NOT EXISTS (SELECT FROM permissions WHERE id IN ('audit.membership.read','audit.rbac.read'))
		AND NOT EXISTS (SELECT FROM passkey_step_up WHERE purpose='membership_status')`).Scan(&d4Removed)
	if err != nil || !d4Removed {
		t.Fatalf("rollback left D4 structures, permissions or proof: %v", err)
	}
	assertPostgresCode(t, c, "23514", insertStepUp, "b1", "membership_status", target)
	assertPostgresCode(t, c, "23514", `INSERT INTO permissions VALUES ('audit.rbac.read')`)
}

// Compare full fixture rows, including original IDs, timestamps, reasons and actors.
// 比对完整的历史记录，包括原标识、时间、原因和操作者。
func legacySnapshot(t *testing.T, c *pgx.Conn) string {
	t.Helper()
	var data string
	err := c.QueryRow(t.Context(), `SELECT jsonb_build_array(
		(SELECT jsonb_agg(to_jsonb(u) ORDER BY id) FROM users u),
		(SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM sessions s),
		(SELECT jsonb_agg(to_jsonb(p) ORDER BY user_id) FROM account_profiles p),
		(SELECT jsonb_agg(to_jsonb(m)-'version' ORDER BY user_id) FROM memberships m),
		(SELECT jsonb_agg(to_jsonb(h) ORDER BY id) FROM membership_status_history h),
		(SELECT jsonb_agg(to_jsonb(d) ORDER BY id) FROM membership_departments d),
		(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM role_assignments r),
		(SELECT jsonb_agg(to_jsonb(p) ORDER BY flow_id) FROM passkey_step_up p WHERE purpose='rbac_grant'))::text`).Scan(&data)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func isolatedLogin(t *testing.T, owner *pgx.Conn, suffix string) (*pgx.Conn, string) {
	t.Helper()
	ctx := t.Context()
	cfg := owner.Config()
	cfg.User = cfg.Database + suffix
	cfg.Password = rand.Text()
	role := pgx.Identifier{cfg.User}.Sanitize()
	if _, err := owner.Exec(ctx, `CREATE ROLE `+role+` LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '`+cfg.Password+`'`); err != nil {
		t.Fatal("cannot provision isolated runtime login")
	}
	t.Cleanup(func() {
		if _, err := owner.Exec(context.Background(), `DROP OWNED BY `+role+`; DROP ROLE `+role); err != nil {
			t.Errorf("cannot remove isolated runtime login: %v", err)
		}
	})
	if _, err := owner.Exec(ctx, `GRANT USAGE ON SCHEMA public TO `+role); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot connect as the isolated runtime login")
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn, role
}

func migrateWithRuntimeLogin(t *testing.T, owner *pgx.Conn, dsn string) *pgx.Conn {
	t.Helper()
	runtime, role := isolatedLogin(t, owner, "_app")
	if _, err := owner.Exec(t.Context(), `ALTER DEFAULT PRIVILEGES IN SCHEMA public
		GRANT SELECT,INSERT,UPDATE,DELETE ON TABLES TO `+role+`;
		ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE,SELECT ON SEQUENCES TO `+role); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	return runtime
}

func TestAuditRuntimeLoginCannotMutateAuditEvents(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	runtime := migrateWithRuntimeLogin(t, owner, dsn)
	ctx := t.Context()
	var restricted bool
	err := runtime.QueryRow(ctx, `SELECT current_user = $1 AND session_user = current_user AND NOT rolsuper AND NOT rolbypassrls
		AND NOT pg_has_role(current_user, c.relowner, 'MEMBER') AND has_table_privilege('audit_events','SELECT')
		AND NOT has_table_privilege('audit_events','INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER')
		FROM pg_roles, pg_class c WHERE rolname = current_user AND c.oid = 'audit_events'::regclass`, runtime.Config().User).Scan(&restricted)
	if err != nil || !restricted {
		t.Fatalf("runtime login has unexpected audit privileges: %v", err)
	}
	if _, err = runtime.Exec(ctx, `WITH u AS (INSERT INTO users(email,login_name,display_name)
		VALUES ('audit@example.invalid','audit-test','Fixture') RETURNING id)
		INSERT INTO memberships(user_id,status) SELECT id,'pending' FROM u`); err != nil {
		t.Fatal(err)
	}
	if _, err = runtime.Exec(ctx, `CREATE TEMP TABLE audit_events (id int);
		INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at)
		VALUES(decode(repeat('21',32),'hex'),'runtime@example.invalid','runtime','Fixture',now()+interval '1 day');
		UPDATE invitations SET revoked_at=now(), active_slot=false;
		DROP TABLE pg_temp.audit_events`); err != nil {
		t.Fatal(err)
	}
	var recorded bool
	err = runtime.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(actor_source='system' AND actor_id IS NULL AND
		reason IS NULL AND operator IS NULL AND target_user_id IS NULL AND invitation_id=i.id)
		AND NOT has_function_privilege('audit_invitation_change()', 'EXECUTE')
		FROM audit_events e CROSS JOIN invitations i WHERE target_type='invitation'`).Scan(&recorded)
	if err != nil || !recorded {
		t.Fatalf("runtime invitation writes failed to append protected events: %v", err)
	}
	assertPostgresCode(t, runtime, "42501", `ALTER TABLE invitations DISABLE TRIGGER audit_invitation_insert`)
	const readEvent = `SELECT to_jsonb(e)::text FROM audit_events e WHERE operation='membership.created'`
	var original string
	if err = runtime.QueryRow(ctx, readEvent).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`UPDATE audit_events SET reason='changed'`, `DELETE FROM audit_events`, `TRUNCATE audit_events`} {
		assertPostgresCode(t, runtime, "42501", query)
		assertPostgresCode(t, owner, "23514", query)
	}
	assertPostgresCode(t, runtime, "42501", `INSERT INTO audit_events(domain,operation,actor_source,target_type,target_user_id,after_state,correlation_id)
		SELECT domain,operation,actor_source,target_type,target_user_id,after_state,correlation_id FROM audit_events`)
	assertPostgresCode(t, runtime, "42501", `ALTER TABLE audit_events DISABLE TRIGGER audit_events_immutable`)
	var intact string
	if err = runtime.QueryRow(ctx, readEvent).Scan(&intact); err != nil || intact != original {
		t.Fatalf("audit record changed: %v", err)
	}
}
