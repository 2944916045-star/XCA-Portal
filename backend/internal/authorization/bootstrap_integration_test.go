//go:build integration

package authorization_test

import (
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func setupLegacyRBAC(t *testing.T) (fixture, string) {
	t.Helper()
	f := setup(t)
	dsn := f.db.Config().ConnString()
	check(t, migrations.MigrateTo(dsn, 11), nil)
	var version int
	check(t, f.db.QueryRow(f.ctx, `SELECT version FROM schema_migrations WHERE NOT dirty`).Scan(&version), nil)
	if version != 11 {
		t.Fatalf("expected a clean v11 database, got v%d", version)
	}
	return f, dsn
}

func (f fixture) legacyAccess(t *testing.T, id string) string {
	t.Helper()
	var assignment string
	check(t, f.db.QueryRow(f.ctx, `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
		VALUES ($1,'access_admin','global','cli','legacy-operator','original grant') RETURNING id::text`, id).Scan(&assignment), nil)
	return assignment
}

func TestBootstrapSerializesMembershipAndRoleHistory(t *testing.T) {
	f := setup(t)
	first, _ := f.user(t, "first", false)
	second, _ := f.user(t, "second", false)
	barrier := f.barrier(t, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, first)
	one := async(func() error { _, err := f.op("bootstrap", first, "", ""); return err })
	f.waitForLockWaiters(t, 1)
	two := async(func() error { _, err := f.op("bootstrap", second, "", ""); return err })
	f.waitForLockWaiters(t, 2)
	check(t, barrier.Commit(f.ctx), nil)
	check(t, <-one, nil)
	check(t, <-two, az.ErrConflict)
	var correct bool
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*)=1 AND bool_and(user_id=$1 AND status='active' AND version=2)
		AND (SELECT count(*)=2 FROM membership_status_history)
		AND (SELECT count(*)=3 AND bool_and(user_id=$1 AND revoked_at IS NULL) FROM role_assignments)
		AND (SELECT count(*)=5 AND count(DISTINCT correlation_id)=1 AND bool_and(target_user_id=$1) FROM audit_events)
		FROM memberships`, first).Scan(&correct), nil)
	if !correct {
		t.Fatal("concurrent bootstraps did not leave one complete membership and exactly three roles")
	}
}

func TestBootstrapReusesActiveMembershipWithoutOverridingOtherStatuses(t *testing.T) {
	f := setup(t)
	admin, token, existing := f.memberAdmin(t, "first-admin")
	other, _ := f.user(t, "other", false)
	disabled, _ := f.user(t, "disabled", false)
	_, err := f.op("disable-account", disabled, "", "")
	check(t, err, nil)
	for _, action := range []string{"bootstrap", "recover", "grant"} {
		var role az.Role
		if action == "grant" {
			role = az.ActivityAdmin
		}
		_, err := f.op(action, disabled, "", role)
		check(t, err, az.ErrAccountInactive)
		if err.Error() != "assignment_conflict: account_inactive" {
			t.Fatalf("incorrect disabled account diagnosis: %v", err)
		}
	}
	members := account.New(f.db)
	for _, state := range []string{"pending", "active", "suspended", "left"} {
		check(t, members.SetMembershipStatus(f.ctx, other, state), nil)
		if state == "active" {
			continue
		}
		for _, op := range []struct {
			action string
			role   az.Role
		}{{"bootstrap", ""}, {"grant", az.MembershipAdmin}} {
			_, err := f.op(op.action, other, "", op.role)
			check(t, err, az.ErrConflict)
			if err.Error() != "assignment_conflict: membership_inactive ("+state+")" {
				t.Fatalf("incorrect CLI diagnosis for %s: %v", state, err)
			}
		}
	}
	check(t, members.SetDepartmentAssignment(f.ctx, admin, "ai", true), nil)
	access, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	if access.Role != az.AccessAdmin || !access.Effective || access.GrantSource != "cli_bootstrap" {
		t.Fatalf("wrong bootstrap result: %+v", access)
	}
	var preserved bool
	check(t, f.db.QueryRow(f.ctx, `SELECT status='active' AND version=3
		AND (SELECT count(*)=2 FROM membership_status_history WHERE user_id=$1)
		AND EXISTS (SELECT FROM membership_departments WHERE user_id=$1 AND department_slug='ai' AND ended_at IS NULL)
		AND (SELECT count(*)=3 AND bool_or(id=$2 AND revoked_at IS NULL) FROM role_assignments)
		AND (SELECT count(*)=2 FROM audit_events WHERE correlation_id=(SELECT correlation_id FROM audit_events WHERE role_assignment_id=$3))
		FROM memberships WHERE user_id=$1`, admin, existing.ID, access.ID).Scan(&preserved), nil)
	if !preserved {
		t.Fatal("bootstrap recreated membership, dropped a department or replaced a prior grant")
	}
	intent := az.Intent{Purpose: "rbac_grant", Role: az.MembershipAdmin, Scope: az.Global()}
	missing, _ := f.user(t, "non-member", false)
	for _, target := range []string{missing, other} {
		intent.UserID = target
		if err := f.service.CheckIntent(f.ctx, token, intent); err != az.ErrConflict {
			t.Fatalf("web intent exposed private membership details: %v", err)
		}
	}
}

func TestLegacyRecoveryReplacesAccessAtomicallyBeforeUpgrade(t *testing.T) {
	f, dsn := setupLegacyRBAC(t)
	admin, token := f.user(t, "legacy", false)
	original := f.legacyAccess(t, admin)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, az.ErrConflict)
	_, err = f.service.Catalog(f.ctx, token)
	check(t, err, az.ErrForbidden)
	_, err = f.db.Exec(f.ctx, `CREATE FUNCTION reject_recovery_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'fixture failure'; END $$;
		CREATE TRIGGER reject_recovery BEFORE INSERT ON audit_events FOR EACH ROW
		WHEN (NEW.operation='role.recover') EXECUTE FUNCTION reject_recovery_audit()`)
	check(t, err, nil)
	result, err := f.op("recover", admin, "", "")
	check(t, err, az.ErrUnavailable)
	var rolledBack bool
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*)=1 AND bool_and(id=$1 AND revoked_at IS NULL)
		AND NOT EXISTS (SELECT FROM memberships) AND NOT EXISTS (SELECT FROM membership_status_history)
		AND (SELECT count(*)=1 AND bool_and(role_assignment_id=$1 AND operation='role.granted') FROM audit_events)
		FROM role_assignments`, original).Scan(&rolledBack), nil)
	if !rolledBack || result.ID != "" {
		t.Fatal("failed recovery did not preserve the original grant, membership and audit history")
	}
	_, err = f.db.Exec(f.ctx, `DROP TRIGGER reject_recovery ON audit_events`)
	check(t, err, nil)
	result, err = f.op("recover", admin, "", "")
	check(t, err, nil)
	if !result.Effective || result.ID == original || result.GrantSource != "cli_recover" || result.GrantOperator == nil {
		t.Fatalf("missing new recovery grant: %+v", result)
	}
	var audited bool
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*)=6 AND count(DISTINCT correlation_id)=1
		AND bool_and(actor_source='cli' AND operator='local test operator' AND reason='isolated integration test')
		AND count(*) FILTER (WHERE operation='role.revoked' AND role_assignment_id=$1)=1
		AND count(*) FILTER (WHERE operation='role.recover' AND role_assignment_id=$2)=1
		AND count(*) FILTER (WHERE operation='role.granted' AND role_id IN ('activity_admin','membership_admin'))=2
		AND count(*) FILTER (WHERE target_type='membership')=2
		FROM audit_events WHERE correlation_id=(SELECT correlation_id FROM audit_events WHERE role_assignment_id=$2)`, original, result.ID).Scan(&audited), nil)
	if !audited {
		t.Fatal("recovery did not correlate the old revocation, membership, grants and recovery decision")
	}
	check(t, migrations.Up(dsn), nil)
	state, err := f.service.MyPermissions(f.ctx, token)
	check(t, err, nil)
	if len(state.Roles) != 3 || !slices.Contains(state.Permissions, az.AssignmentGrant) {
		t.Fatalf("recovered administrator lost access after upgrade: %+v", state)
	}
	_, err = f.op("recover", admin, "", "")
	check(t, err, az.ErrConflict)
	_, err = f.op("revoke", "", result.ID, "")
	check(t, err, az.ErrLastAdmin)
}

func TestRecoveryAfterUpgradeRequiresHistoricalButNoEffectiveAdmin(t *testing.T) {
	f, dsn := setupLegacyRBAC(t)
	former, _ := f.user(t, "former", true)
	_, err := f.op("bootstrap", former, "", "")
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `UPDATE users SET status='disabled' WHERE id=$1`, former)
	check(t, err, nil)
	check(t, migrations.Up(dsn), nil)
	_, err = f.op("recover", former, "", "")
	check(t, err, az.ErrAccountInactive)
	inactive, _ := f.user(t, "inactive", false)
	for _, status := range []string{"pending", "active", "suspended", "left"} {
		check(t, account.New(f.db).SetMembershipStatus(f.ctx, inactive, status), nil)
		if status != "active" {
			_, err = f.op("recover", inactive, "", "")
			check(t, err, az.ErrConflict)
		}
	}
	first, _ := f.user(t, "approved", false)
	second, _ := f.user(t, "other", true)
	_, err = f.op("bootstrap", first, "", "")
	check(t, err, az.ErrConflict)
	_, err = f.bundle(second, "full_admin")
	check(t, err, az.ErrConflict)
	barrier := f.barrier(t, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, first)
	one := async(func() error { _, err := f.op("recover", first, "", ""); return err })
	f.waitForLockWaiters(t, 1)
	two := async(func() error { _, err := f.op("recover", second, "", ""); return err })
	f.waitForLockWaiters(t, 2)
	check(t, barrier.Commit(f.ctx), nil)
	check(t, <-one, nil)
	check(t, <-two, az.ErrConflict)
	var recovered bool
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*)=3 AND bool_and(user_id=$1) AND count(*) FILTER (WHERE grant_source='cli_recover')=1
		AND (SELECT count(*)=5 AND count(DISTINCT correlation_id)=1 FROM audit_events WHERE target_user_id=$1)
		FROM role_assignments WHERE user_id<>$2`, first, former).Scan(&recovered), nil)
	if !recovered {
		t.Fatal("concurrent recovery left an incomplete or unauthorized role set")
	}
}
