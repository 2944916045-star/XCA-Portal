//go:build integration

package authorization_test

import (
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestOperationalAuditAndAtomicRollback(t *testing.T) {
	f := setup(t)
	admin, _ := f.user(t, "bootstrap", false)
	target, _ := f.user(t, "managed", true)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	role, err := f.op("grant", target, "", az.MembershipAdmin)
	check(t, err, nil)
	var ok bool
	check(t, f.db.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM audit_events WHERE operation='role.bootstrap' AND domain='rbac' AND target_user_id=$1 AND actor_source='cli' AND operator='local test operator')`, admin).Scan(&ok), nil)
	if !ok {
		t.Fatal("missing bootstrap operator attribution")
	}
	_, err = f.db.Exec(f.ctx, `CREATE FUNCTION reject_test_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated audit fault'; END $$;
	CREATE TRIGGER reject_test_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_test_audit()`)
	check(t, err, nil)
	_, err = f.op("disable-account", target, "", "")
	check(t, err, az.ErrUnavailable)
	check(t, f.db.QueryRow(f.ctx, `SELECT u.status='active' AND a.revoked_at IS NULL AND s.revoked_at IS NULL FROM users u JOIN sessions s ON s.user_id=u.id JOIN role_assignments a ON a.user_id=u.id WHERE a.id=$1`, role.ID).Scan(&ok), nil)
	if !ok {
		t.Fatal("audit failure committed business changes")
	}
	_, err = f.db.Exec(f.ctx, `DROP TRIGGER reject_test_audit ON audit_events`)
	check(t, err, nil)
	_, err = f.op("disable-account", target, "", "")
	check(t, err, nil)
	check(t, f.db.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM audit_events p JOIN audit_events c ON c.upstream_event_id=p.id AND c.correlation_id=p.correlation_id WHERE p.operation='account.disabled' AND p.actor_source='cli' AND p.operator='local test operator' AND p.reason='isolated integration test' AND c.operation='role.revoked' AND c.role_assignment_id=$1)`, role.ID).Scan(&ok), nil)
	if !ok {
		t.Fatal("missing linked account and role audit")
	}
}

func TestMembershipExitLinksDepartmentAndRoleEvents(t *testing.T) {
	f := setup(t)
	id, _, role := f.memberAdmin(t, "leaving")
	members := account.New(f.db)
	check(t, members.SetDepartmentAssignment(f.ctx, id, "ai", true), nil)
	check(t, members.SetMembershipStatus(f.ctx, id, "left"), nil)
	var departments, roles int
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FILTER (WHERE c.operation='department.ended' AND c.domain='membership' AND c.department_slug='ai'), count(*) FILTER (WHERE c.operation='role.revoked' AND c.domain='rbac' AND c.role_assignment_id=$2) FROM audit_events p JOIN audit_events c ON c.upstream_event_id=p.id AND c.correlation_id=p.correlation_id WHERE p.target_user_id=$1 AND p.after_state='left' AND p.domain='membership'`, id, role.ID).Scan(&departments, &roles), nil)
	if departments != 1 || roles != 1 {
		t.Fatalf("expected one linked department end and role revocation, got %d and %d", departments, roles)
	}
}
