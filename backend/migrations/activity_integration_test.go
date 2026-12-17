//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestActivityMigrationConstraintsAndRollback(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 9); err != nil {
		t.Fatal(err)
	}
	if err := migrations.MigrateTo(dsn, 10); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, dsn)
	ctx := t.Context()
	assertMigrationVersion(t, conn, 10)

	var actorID, memberID string
	if err := conn.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name) VALUES ('act-admin@example.invalid','act-admin','Act Admin') RETURNING id::text`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name) VALUES ('act-member@example.invalid','act-member','Act Member') RETURNING id::text`).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO memberships(user_id,status,joined_at) VALUES ($1,'active',now()), ($2,'active',now())`, actorID, memberID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason) VALUES ($1,'activity_admin','global','cli','ops','Initial activity admin')`, actorID); err != nil {
		t.Fatal(err)
	}

	var activityID, checkpointID string
	if err := conn.QueryRow(ctx, `INSERT INTO activities(slug,title,category,starts_at,ends_at,created_by,updated_by)
		VALUES ('spring-tech-talk','Spring Tech Talk','tech_talk',now()+interval '1 day',now()+interval '1 day 2 hours',$1,$1)
		RETURNING id::text`, actorID).Scan(&activityID); err != nil {
		t.Fatal(err)
	}

	// Reject skipping published or modifying archived activities.
	// 拒绝跳过发布阶段或修改已归档活动。
	assertPostgresCode(t, conn, "23514", `UPDATE activities SET status='completed', updated_by=$2 WHERE id=$1`, activityID, actorID)
	if _, err := conn.Exec(ctx, `UPDATE activities SET status='published', updated_by=$2 WHERE id=$1`, activityID, actorID); err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, conn, "23514", `DELETE FROM activities WHERE id=$1`, activityID)

	if err := conn.QueryRow(ctx, `INSERT INTO activity_checkpoints(activity_id,kind,title) VALUES ($1,'check_in','Entry Check-in') RETURNING id::text`, activityID).Scan(&checkpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO activity_organizers(activity_id,user_id,assigned_by) VALUES ($1,$2,$3)`, activityID, memberID, actorID); err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, conn, "23505", `INSERT INTO activity_organizers(activity_id,user_id,assigned_by) VALUES ($1,$2,$3)`, activityID, memberID, actorID)

	// Suspending membership revokes both activity_admin and active organizer assignments.
	// 暂停成员资格会同步撤销 activity_admin 角色与有效活动负责人关系。
	if _, err := conn.Exec(ctx, `UPDATE memberships SET status='suspended' WHERE user_id=$1`, memberID); err != nil {
		t.Fatal(err)
	}
	var organizerRevoked bool
	if err := conn.QueryRow(ctx, `SELECT revoked_at IS NOT NULL AND revoke_source='membership_lifecycle' FROM activity_organizers WHERE activity_id=$1 AND user_id=$2`, activityID, memberID).Scan(&organizerRevoked); err != nil || !organizerRevoked {
		t.Fatalf("expected membership suspension to revoke organizer: revoked=%v err=%v", organizerRevoked, err)
	}
	if _, err := conn.Exec(ctx, `UPDATE memberships SET status='suspended' WHERE user_id=$1`, actorID); err != nil {
		t.Fatal(err)
	}
	var roleRevoked bool
	if err := conn.QueryRow(ctx, `SELECT revoked_at IS NOT NULL AND revoke_source='membership_lifecycle' FROM role_assignments WHERE user_id=$1 AND role_id='activity_admin'`, actorID).Scan(&roleRevoked); err != nil || !roleRevoked {
		t.Fatalf("expected membership suspension to revoke activity_admin: revoked=%v err=%v", roleRevoked, err)
	}

	// Enforce unique valid attendance and immutable audit history.
	// 强制单节点唯一有效签到以及审计日志不可变。
	if _, err := conn.Exec(ctx, `INSERT INTO activity_attendance(activity_id,checkpoint_id,user_id,verification_method,recorded_by,override_reason)
		VALUES ($1,$2,$3,'manual',$4,'On-site verification')`, activityID, checkpointID, memberID, actorID); err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, conn, "23505", `INSERT INTO activity_attendance(activity_id,checkpoint_id,user_id,verification_method,recorded_by,override_reason)
		VALUES ($1,$2,$3,'manual',$4,'Duplicate manual record')`, activityID, checkpointID, memberID, actorID)
	assertPostgresCode(t, conn, "23514", `DELETE FROM activity_attendance WHERE activity_id=$1`, activityID)
	assertPostgresCode(t, conn, "23514", `DELETE FROM activity_audit_events WHERE activity_id=$1`, activityID)

	// Verify projection token expiry, immutability, and automatic lifecycle revocation.
	// 验证投影令牌有效期、不可变性及活动结束时的自动撤销。
	digest := make([]byte, 32)
	digest[0] = 0x42
	assertPostgresCode(t, conn, "23514", `INSERT INTO activity_projection_tokens(activity_id,token_digest,created_by,expires_at)
		VALUES ($1,$2,$3,clock_timestamp() - interval '1 minute')`, activityID, digest, actorID)
	var tokenID string
	if err := conn.QueryRow(ctx, `INSERT INTO activity_projection_tokens(activity_id,token_digest,created_by,expires_at)
		VALUES ($1,$2,$3,clock_timestamp() + interval '2 hours') RETURNING id::text`, activityID, digest, actorID).Scan(&tokenID); err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, conn, "23514", `DELETE FROM activity_projection_tokens WHERE id=$1`, tokenID)
	if _, err := conn.Exec(ctx, `UPDATE activities SET status='completed', updated_by=$2 WHERE id=$1`, activityID, actorID); err != nil {
		t.Fatal(err)
	}
	var tokenRevoked bool
	if err := conn.QueryRow(ctx, `SELECT revoked_at IS NOT NULL AND revoke_source='activity_lifecycle' FROM activity_projection_tokens WHERE id=$1`, tokenID).Scan(&tokenRevoked); err != nil || !tokenRevoked {
		t.Fatalf("expected completion to revoke projection token: revoked=%v err=%v", tokenRevoked, err)
	}
	assertPostgresCode(t, conn, "23514", `UPDATE activity_projection_tokens SET revoked_at=NULL, revoked_by=NULL, revoke_source=NULL WHERE id=$1`, tokenID)

	var auditCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM activity_audit_events WHERE activity_id=$1`, activityID).Scan(&auditCount); err != nil || auditCount < 5 {
		t.Fatalf("expected >=5 activity audit events, got %d (%v)", auditCount, err)
	}

	// Verify clean rollback from v10 to v9 and re-upgrade back to v10.
	// 验证从 v10 干净回退到 v9 并重新升级回 v10。
	if err := migrations.Down(dsn); err != nil {
		t.Fatalf("down from v10: %v", err)
	}
	assertMigrationVersion(t, conn, 9)
	var removed bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('activities') IS NULL AND NOT EXISTS (SELECT FROM roles WHERE id='activity_admin')`).Scan(&removed); err != nil || !removed {
		t.Fatalf("expected v10 tables and activity_admin removed on rollback: removed=%v err=%v", removed, err)
	}
	if err := migrations.MigrateTo(dsn, 10); err != nil {
		t.Fatalf("re-up to v10: %v", err)
	}
	assertMigrationVersion(t, conn, 10)
}

func TestActivityRotationMigration(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 12); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	c := connect(t, dsn)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := migrations.CheckActivitySchema(ctx, pool); err == nil {
		t.Fatal("API accepted the old 15-second minimum")
	}
	execPreset(t, c, `INSERT INTO users(email,login_name,display_name) VALUES ('pulse@example.invalid','pulse','Pulse');
		INSERT INTO activities(slug,title,category,starts_at,ends_at,created_by,updated_by)
			SELECT 'pulse-test','Pulse','tech_talk',now(),now()+interval '1 hour',id,id FROM users;
		INSERT INTO activity_checkpoints(activity_id,kind,title) SELECT id,'check_in','Entry' FROM activities;
		INSERT INTO activity_checkin_sessions(activity_id,checkpoint_id,status,epoch_salt,rotation_seconds,grace_seconds,opened_by)
			SELECT a.id,c.id,'open',decode(repeat('01',32),'hex'),15,30,a.created_by
			FROM activities a JOIN activity_checkpoints c ON c.activity_id=a.id`)
	assertIntervals := func(checkpoint, session int, status string) {
		t.Helper()
		var preserved bool
		err := c.QueryRow(ctx, `SELECT c.rotation_seconds=$1 AND s.rotation_seconds=$2 AND s.status=$3
			AND c.grace_seconds=15 AND s.grace_seconds=30 FROM activity_checkpoints c
			JOIN activity_checkin_sessions s ON s.checkpoint_id=c.id`, checkpoint, session, status).Scan(&preserved)
		if err != nil || !preserved {
			t.Fatalf("expected checkpoint %ds and %s session %ds with unchanged grace periods: %v", checkpoint, status, session, err)
		}
	}
	for range 2 {
		if err := migrations.Up(dsn); err != nil {
			t.Fatal(err)
		}
		assertMigrationVersion(t, c, latestMigration)
		assertIntervals(30, 15, "open")
	}
	if err := migrations.CheckActivitySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}

	const checkpoint = `UPDATE activity_checkpoints SET rotation_seconds=$1`
	const session = `UPDATE activity_checkin_sessions SET rotation_seconds=$1`
	if err := migrations.MigrateTo(dsn, 12); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 12)
	assertIntervals(30, 15, "open")
	assertPostgresCode(t, c, "23514", checkpoint, 14)
	assertPostgresCode(t, c, "23514", session, 14)
	if err := migrations.MigrateTo(dsn, 13); err != nil {
		t.Fatal(err)
	}
	for _, update := range []string{checkpoint, session} {
		assertPostgresCode(t, c, "23514", update, 7)
		assertPostgresCode(t, c, "23514", update, 121)
		if _, err := c.Exec(ctx, update, 120); err != nil {
			t.Fatal(err)
		}
	}
	assertIntervals(120, 120, "open")
	execPreset(t, c, `INSERT INTO email_challenges(flow_id,email,user_id,otp_digest,key_version,expires_at,profile_request)
		SELECT 'profile',email,id,decode(repeat('ab',32),'hex'),1,now()+interval '10 minutes',decode(repeat('cd',32),'hex') FROM users`)

	refuseDown := func() {
		t.Helper()
		if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "require migration 000013") || strings.Contains(err.Error(), dsn) {
			t.Fatalf("missing safe short-interval rollback diagnostic: %v", err)
		}
		assertMigrationVersion(t, c, 13)
		requirePreset(t, c, "short interval rollback discarded a profile code",
			`SELECT profile_request=decode(repeat('cd',32),'hex') FROM email_challenges WHERE flow_id='profile'`)
	}
	execPreset(t, c, `UPDATE activity_checkpoints SET rotation_seconds=8`)
	refuseDown()
	assertIntervals(8, 120, "open")
	execPreset(t, c, `UPDATE activity_checkpoints SET rotation_seconds=120;
		UPDATE activity_checkin_sessions SET rotation_seconds=8,status='closed',closed_at=clock_timestamp(),closed_by=opened_by`)
	refuseDown()
	assertIntervals(120, 8, "closed")
}

func TestOldV10RejectionControlledRecoveryAndRuntimeAuditRole(t *testing.T) {
	// A fresh installation only gives the runtime role read access to activity audit events.
	// 全新数据库只给运行角色授予活动审计表的读取权限。
	t.Run("fresh_init_and_runtime_audit_role", func(t *testing.T) {
		dsn := testdb.New(t)
		owner := connect(t, dsn)
		runtime := migrateWithRuntimeLogin(t, owner, dsn)
		ctx := t.Context()
		assertMigrationVersion(t, owner, latestMigration)

		var restricted bool
		err := runtime.QueryRow(ctx, `SELECT current_user = $1 AND session_user = current_user AND NOT rolsuper AND NOT rolbypassrls
			AND NOT pg_has_role(current_user, c.relowner, 'MEMBER')
			AND has_table_privilege('activity_audit_events', 'SELECT')
			AND NOT has_table_privilege('activity_audit_events', 'INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER,REFERENCES')
			AND NOT has_function_privilege('activity_audit_record_change()', 'EXECUTE')
			AND NOT has_function_privilege('activity_audit_checkpoint_delete()', 'EXECUTE')
			AND NOT has_function_privilege('activity_categories_audit_change()', 'EXECUTE')
			AND has_table_privilege('activity_checkpoints', 'DELETE')
			FROM pg_roles, pg_class c WHERE rolname = current_user AND c.oid = 'activity_audit_events'::regclass`,
			runtime.Config().User).Scan(&restricted)
		if err != nil || !restricted {
			t.Fatalf("runtime login has unexpected activity_audit_events privileges: restricted=%v err=%v", restricted, err)
		}
		for _, q := range []string{
			`INSERT INTO activity_audit_events DEFAULT VALUES`,
			`UPDATE activity_audit_events SET reason = 'tamper'`,
			`DELETE FROM activity_audit_events`,
			`TRUNCATE activity_audit_events`,
		} {
			assertPostgresCode(t, runtime, "42501", q)
		}
		// API startup check succeeds even under the restricted non-owner runtime role.
		// 受限运行角色同样可以通过 API 启动期活动结构校验。
		rtPool, err := pgxpool.New(ctx, runtime.Config().ConnString())
		if err != nil {
			t.Fatal(err)
		}
		defer rtPool.Close()
		if err := migrations.CheckActivitySchema(ctx, rtPool); err != nil {
			t.Fatalf("expected runtime CheckActivitySchema to pass, got %v", err)
		}
	})

	// 2. Old pre-hardening local v10: Up & API startup MUST reject; Down -> Up recovers cleanly and preserves 100% of D1-D5 data.
	// 2. 模拟本地旧版 v10：升级与启动必须拒绝；受控回退至 v9 再升至新版 v10 干净恢复且完整保留 D1-D5 数据。
	t.Run("old_v10_rejected_on_up_and_startup_recovered_via_down_up", func(t *testing.T) {
		dsn := testdb.New(t)
		if err := migrations.MigrateTo(dsn, 9); err != nil {
			t.Fatal(err)
		}
		conn := connect(t, dsn)
		ctx := t.Context()

		// Seed realistic D1-D5 records prior to v10: user, active membership, access_admin role, active session, OIDC client.
		// 在 v9 写入 D1-D5 业务数据：账户、在籍成员、access_admin 角色、有效会话与 OIDC 客户端。
		var userID, sessionID string
		if err := conn.QueryRow(ctx, `INSERT INTO users (email, login_name, display_name)
			VALUES ('d1d5-owner@example.invalid', 'd1d5-owner', 'D1-D5 Owner') RETURNING id::text`).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `INSERT INTO memberships (user_id, status, joined_at) VALUES ($1, 'active', now())`, userID); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `INSERT INTO role_assignments (user_id, role_id, scope, grant_source, grant_operator, grant_reason)
			VALUES ($1, 'access_admin', 'global', 'cli', 'bootstrap-ops', 'Preserve across recovery')`, userID); err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRow(ctx, `INSERT INTO sessions (user_id, session_digest, expires_at, otp_verified_at)
			VALUES ($1, decode(repeat('11', 32), 'hex'), now() + interval '2 hours', now()) RETURNING id::text`, userID).Scan(&sessionID); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `SELECT set_config('xca.operator', 'oidc-ops', true), set_config('xca.reason', 'seed oidc client', true);
			INSERT INTO oidc_clients (id, name, redirect_uris, backchannel_uri, scopes, secret_digest)
			VALUES ('preserve-client', 'Preserve Client', ARRAY['https://client.example.invalid/cb'],
				'https://client.example.invalid/back', ARRAY['openid', 'profile'], decode(repeat('aa', 32), 'hex'))`); err != nil {
			t.Fatal(err)
		}

		// Upgrade to v10, then strip ONLY the D6-Fix hardening additions to recreate the exact pre-hardening local v10 state.
		// 升至 v10 后移除 D6-Fix 新增的两个投影令牌字段与四个触发器/函数，精确复现本地旧版 v10 状态。
		if err := migrations.MigrateTo(dsn, 10); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `
			DROP TRIGGER activity_revoke_tokens_on_role_revoke ON role_assignments;
			DROP FUNCTION activity_revoke_tokens_on_role_revoke();
			DROP TRIGGER activity_revoke_tokens_on_organizer_revoke ON activity_organizers;
			DROP FUNCTION activity_revoke_tokens_on_organizer_revoke();
			DROP TRIGGER activity_revoke_tokens_on_lifecycle ON activities;
			DROP FUNCTION activity_revoke_tokens_on_lifecycle();
			DROP TRIGGER activity_projection_tokens_preserve_history ON activity_projection_tokens;
			DROP FUNCTION activity_projection_tokens_preserve_history();
			ALTER TABLE activity_projection_tokens DROP COLUMN expires_at, DROP COLUMN revoke_source;
		`); err != nil {
			t.Fatal(err)
		}
		assertMigrationVersion(t, conn, 10)

		// Both migrations.Up and API startup CheckActivitySchema MUST refuse the incompatible old v10 schema.
		// migrations.Up 与 API 启动结构检查均必须拒绝旧版 v10。
		if err := migrations.Up(dsn); err == nil || !strings.Contains(err.Error(), "without the expected D6 activity schema") {
			t.Fatalf("expected migrations.Up to reject old v10, got %v", err)
		}
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		if err := migrations.CheckActivitySchema(ctx, pool); err == nil {
			t.Fatal("expected CheckActivitySchema to reject old v10 at API startup")
		}

		// Controlled recovery must pass through the hardened v10 on the way to the current version.
		// 受控回退到 v9 后，再升级至当前版本时必须经过硬化的 v10。
		if err := migrations.Down(dsn); err != nil {
			t.Fatalf("controlled down from old v10 failed: %v", err)
		}
		assertMigrationVersion(t, conn, 9)
		if err := migrations.MigrateTo(dsn, 11); err != nil {
			t.Fatalf("re-up to the last standalone access schema failed: %v", err)
		}
		requirePreset(t, conn, "recovery lost the legacy assignment", `SELECT grant_operator='bootstrap-ops' AND revoked_at IS NULL
 			FROM role_assignments WHERE role_id='access_admin'`)
		recoverGlobal(t, pool, userID)
		if err := migrations.Up(dsn); err != nil {
			t.Fatalf("re-up from v9 through hardened v10 failed: %v", err)
		}
		assertMigrationVersion(t, conn, latestMigration)
		if err := migrations.CheckActivitySchema(ctx, pool); err != nil {
			t.Fatalf("expected CheckActivitySchema to pass after recovery, got %v", err)
		}

		// Verify 100% of D1-D5 records survived untouched and new projection columns exist.
		// 核验 D1-D5 账户、成员、角色、会话与 OIDC 客户端数据完整保留，且投影令牌新字段到位。
		var preserved bool
		if err := conn.QueryRow(ctx, `SELECT
			EXISTS (SELECT FROM users WHERE id = $1::uuid AND login_name = 'd1d5-owner' AND status = 'active')
			AND EXISTS (SELECT FROM memberships WHERE user_id = $1::uuid AND status = 'active')
 			AND EXISTS (SELECT FROM role_assignments WHERE user_id = $1::uuid AND role_id = 'access_admin' AND revoked_at IS NULL AND grant_source='cli_recover')
 			AND EXISTS (SELECT FROM role_assignments WHERE user_id = $1::uuid AND role_id = 'access_admin' AND revoked_at IS NOT NULL AND grant_operator='bootstrap-ops')
			AND EXISTS (SELECT FROM sessions WHERE id = $2::uuid AND user_id = $1::uuid AND revoked_at IS NULL)
			AND EXISTS (SELECT FROM oidc_clients WHERE id = 'preserve-client' AND enabled)
			AND EXISTS (SELECT FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'activity_projection_tokens' AND column_name = 'expires_at')
			AND EXISTS (SELECT FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'activity_projection_tokens' AND column_name = 'revoke_source')`,
			userID, sessionID).Scan(&preserved); err != nil || !preserved {
			t.Fatalf("D1-D5 data or hardened v10 columns missing after recovery: preserved=%v err=%v", preserved, err)
		}
	})
}
