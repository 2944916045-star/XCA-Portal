//go:build integration

package migrations_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const disableSecond = `SELECT set_config('xca.operator','ops',true),set_config('xca.reason','disable account',true);
	UPDATE users SET status='disabled' WHERE login_name='second';`

const suspendSecond = `UPDATE memberships SET status='suspended' WHERE user_id=(SELECT id FROM users WHERE login_name='second');`

func TestLastFullAdministratorProtectedAcrossLifecycleAndRevocation(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	c := migrateWithRuntimeLogin(t, owner, dsn)
	execPreset(t, c, presetApprover+completeApprover+secondMember+grantSecondOrdinary)
	for _, change := range []string{
		revokeActivity,
		strings.Replace(revokeActivity, "activity_admin", "membership_admin", 1),
		strings.Replace(revokeActivity, "activity_admin", "access_admin", 1),
		strings.Replace(disableSecond, "second", "approver", 1),
		strings.Replace(suspendSecond, "second", "approver", 1),
		`UPDATE memberships SET status='left'`,
	} {
		var pgErr *pgconn.PgError
		if _, err := c.Exec(t.Context(), change); !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "last_full_admin" {
			t.Fatalf("last administrator not protected by the directory guard: %v", err)
		}
	}
	requirePreset(t, c, "denial left partial lifecycle changes", `SELECT NOT EXISTS (SELECT FROM role_assignments WHERE revoked_at IS NOT NULL)
		AND NOT EXISTS (SELECT FROM memberships WHERE status<>'active') AND NOT EXISTS (SELECT FROM users WHERE status<>'active')
		AND NOT EXISTS (SELECT FROM audit_events WHERE operation IN ('role.revoked','account.disabled','membership.status_changed'))`)
	execPreset(t, c, grantSecondAccess)
	assertPostgresCode(t, c, "23514", `UPDATE users SET status='disabled'`)
	assertPostgresCode(t, c, "23514", `UPDATE memberships SET status='suspended'`)
	assertPostgresCode(t, c, "23514", `UPDATE role_assignments SET revoked_at=clock_timestamp(),revoke_source='cli',
		revoke_reason='end activity',revoke_operator='ops' WHERE role_id='activity_admin'`)
	for _, change := range []string{disableSecond, suspendSecond, strings.Replace(suspendSecond, "suspended", "left", 1)} {
		execPreset(t, c, `BEGIN;`+change)
		requirePreset(t, c, "lifecycle lost a revocation, audit or parent correlation", `SELECT count(*)=3 AND count(DISTINCT parent.id)=1
			AND bool_and(a.revoked_at IS NOT NULL AND e.correlation_id=parent.correlation_id)
			FROM users u JOIN role_assignments a ON a.user_id=u.id JOIN audit_events e ON e.role_assignment_id=a.id AND e.operation='role.revoked'
			JOIN audit_events parent ON parent.id=e.upstream_event_id AND parent.operation IN ('membership.status_changed','account.disabled')
			WHERE u.login_name='second'`)
		execPreset(t, c, `ROLLBACK`)
	}
}

func TestWebAccessRequiresFullActorAndEndsWithAnOrdinaryGrant(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	c := migrateWithRuntimeLogin(t, owner, dsn)
	execPreset(t, c, presetApprover+secondMember)
	assertPostgresCode(t, c, "23514", grantSecondAccess)
	execPreset(t, c, grantSecondOrdinary)
	const webGrant = `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,granted_by,grant_reason)
		SELECT u.id,'access_admin','global','web',actor.id,'approved full bundle' FROM users u CROSS JOIN users actor
		WHERE u.login_name='second' AND actor.login_name='approver';`
	assertPostgresCode(t, c, "23514", webGrant)
	execPreset(t, c, completeApprover+webGrant)
	const webEnd = `UPDATE role_assignments SET revoked_at=clock_timestamp(),revoke_source='web',
		revoked_by=(SELECT id FROM users WHERE login_name='approver'),revoke_reason='end delegation'
		WHERE user_id=(SELECT id FROM users WHERE login_name='second') AND role_id='activity_admin';`
	assertPostgresCode(t, c, "23514", strings.Replace(webEnd, "activity_admin", "access_admin", 1))
	execPreset(t, c, webEnd)
	requirePreset(t, c, "ordinary web revocation did not also end and audit access", `SELECT count(*)=2 AND count(DISTINCT e.correlation_id)=1
		AND bool_and(a.revoked_at IS NOT NULL AND e.actor_id=actor.id AND e.actor_source='web' AND e.reason='end delegation')
		FROM role_assignments a JOIN audit_events e ON e.role_assignment_id=a.id AND e.operation='role.revoked'
		JOIN users actor ON actor.login_name='approver' WHERE a.role_id IN ('activity_admin','access_admin')`)
	execPreset(t, c, `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
		SELECT id,'activity_admin','global','cli','ops','restore activity only' FROM users WHERE login_name='second'`)
	requirePreset(t, c, "ordinary grant resurrected access", `SELECT count(*)=2 AND bool_and(role_id<>'access_admin')
		FROM role_assignments a JOIN users u ON u.id=a.user_id WHERE u.login_name='second' AND a.revoked_at IS NULL`)
	refuseRoleDowngrade(t, dsn, owner)
}

func TestStaleSnapshotCannotRemoveTheSurvivingAdministrator(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, presetApprover+completeApprover+secondMember+grantSecondOrdinary+grantSecondAccess)
	other := connect(t, dsn)
	tx, err := other.BeginTx(t.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT id FROM role_assignments WHERE role_id='access_admin'`); err != nil {
		t.Fatal(err)
	}
	execPreset(t, c, revokeActivity)
	var pgErr *pgconn.PgError
	if _, err := tx.Exec(t.Context(), suspendSecond); !errors.As(err, &pgErr) || pgErr.Code != "40001" {
		t.Fatalf("stale eligibility snapshot was not rejected: %v", err)
	}
	assertPostgresCode(t, c, "23514", disableSecond)
	requirePreset(t, c, "surviving global administrator was lost", `SELECT count(*)=3 FROM role_assignments a
		JOIN users u ON u.id=a.user_id JOIN memberships m ON m.user_id=u.id WHERE u.login_name='second'
		AND a.revoked_at IS NULL AND m.status='active' AND u.status='active'`)
}
