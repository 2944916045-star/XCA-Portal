//go:build integration

package authorization_test

import (
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestRoleBundles(t *testing.T) {
	f := setup(t)
	admin, _ := f.user(t, "bundle-admin", true)
	member, _ := f.user(t, "bundle-member", true)
	noMember, _ := f.user(t, "bundle-nonmember", false)
	op := authorization.Operation{Action: "grant-bundle", UserID: admin, Bundle: "full_admin", Reason: "approved bundle", Operator: "local test operator"}
	result, err := f.service.GrantBundle(f.ctx, op)
	check(t, err, authorization.ErrConflict)
	if len(result) != 0 {
		t.Fatal("uninitialized role administrator received assignments")
	}
	_, err = f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	result, err = f.service.GrantBundle(f.ctx, op)
	check(t, err, nil)
	if len(result) != 0 {
		t.Fatal("bootstrap did not establish the full bundle or an existing bundle was duplicated")
	}
	op.UserID = noMember
	_, err = f.service.GrantBundle(f.ctx, op)
	check(t, err, authorization.ErrConflict)
	op.UserID = member
	op.Bundle = "operations_admin"
	result, err = f.service.GrantBundle(f.ctx, op)
	check(t, err, nil)
	if len(result) != 2 {
		t.Fatalf("expected two operations roles, got %v", result)
	}
	var events, correlations int
	err = f.db.QueryRow(f.ctx, `SELECT count(*),count(DISTINCT correlation_id) FROM audit_events
        WHERE target_user_id=$1 AND operation='role.granted' AND reason='approved bundle'`, member).Scan(&events, &correlations)
	check(t, err, nil)
	if events != 2 || correlations != 1 {
		t.Fatalf("invalid audit correlation: %d %d", events, correlations)
	}
	op.Bundle = "full_admin"
	result, err = f.service.GrantBundle(f.ctx, op)
	check(t, err, nil)
	if len(result) != 1 || result[0].Role != authorization.AccessAdmin || result[0].GrantSource != "cli" || !result[0].Effective {
		t.Fatalf("upgrading operations should grant only effective access: %+v", result)
	}
	next, _ := f.user(t, "new-global", true)
	op.UserID = next
	result, err = f.service.GrantBundle(f.ctx, op)
	check(t, err, nil)
	if len(result) != 3 || result[2].Role != authorization.AccessAdmin || !result[2].Effective {
		t.Fatalf("expected three grants ending with effective access: %+v", result)
	}
	check(t, f.db.QueryRow(f.ctx, `SELECT count(DISTINCT role_id),count(DISTINCT correlation_id) FROM audit_events
		WHERE target_user_id=$1 AND operation='role.granted' AND actor_source='cli' AND reason='approved bundle'`, next).Scan(&events, &correlations), nil)
	if events != 3 || correlations != 1 {
		t.Fatalf("full bundle did not share one audit correlation: %d %d", events, correlations)
	}
}

func TestRoleBundleRollsBackOnLaterFailure(t *testing.T) {
	f := setup(t)
	admin, _ := f.user(t, "bundle-root", false)
	member, _ := f.user(t, "bundle-target", true)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `CREATE FUNCTION reject_bundle_activity() RETURNS trigger LANGUAGE plpgsql AS $$
    BEGIN
        IF NEW.role_id='activity_admin' THEN RAISE EXCEPTION 'fixture rejection'; END IF;
        RETURN NEW;
    END $$;
    CREATE TRIGGER reject_bundle_activity BEFORE INSERT ON role_assignments
    FOR EACH ROW EXECUTE FUNCTION reject_bundle_activity()`)
	check(t, err, nil)
	result, err := f.service.GrantBundle(f.ctx, authorization.Operation{Action: "grant-bundle", UserID: member,
		Bundle: "full_admin", Reason: "approved bundle", Operator: "local test operator"})
	check(t, err, authorization.ErrUnavailable)
	if len(result) != 0 {
		t.Fatal("returned uncommitted assignments")
	}
	var assignments, events int
	err = f.db.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM role_assignments WHERE user_id=$1),
        (SELECT count(*) FROM audit_events WHERE target_user_id=$1 AND operation='role.granted')`, member).Scan(&assignments, &events)
	check(t, err, nil)
	if assignments != 0 || events != 0 {
		t.Fatalf("partial grant or audit: %d %d", assignments, events)
	}
}
