//go:build integration

package emailcode

import (
	"errors"
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestRoleInvitationActivationCommitsExactRolesOnce(t *testing.T) {
	for _, tc := range []struct {
		preset az.InvitationRolePreset
		roles  []string
	}{
		{"membership_admin", []string{"membership_admin"}},
		{"activity_admin", []string{"activity_admin"}},
		{"operations_admin", []string{"activity_admin", "membership_admin"}},
	} {
		t.Run(string(tc.preset), func(t *testing.T) {
			ctx := t.Context()
			f := prepareMemberActivation(t, tc.preset)
			if !slices.Equal(f.item.Roles, tc.roles) {
				t.Fatalf("stored roles: %v", f.item.Roles)
			}
			if tc.preset == "operations_admin" {
				if _, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_role_event() RETURNS trigger LANGUAGE plpgsql AS $$
					BEGIN RAISE EXCEPTION 'role audit unavailable'; END $$;
					CREATE CONSTRAINT TRIGGER reject_role_event AFTER INSERT ON audit_events DEFERRABLE INITIALLY DEFERRED
					FOR EACH ROW WHEN (NEW.operation='role.granted' AND NEW.role_id='activity_admin') EXECUTE FUNCTION reject_role_event()`); err != nil {
					t.Fatal(err)
				}
				f.assertUnconsumed(t, f.activate(ctx, memberOperation), auth.ErrUnavailable)
				if _, err := f.pool.Exec(ctx, `DROP TRIGGER reject_role_event ON audit_events`); err != nil {
					t.Fatal(err)
				}
			}
			results := make(chan activationResult, 2)
			for _, op := range []string{memberOperation, "4b8bf61a-7691-4d89-92a6-35bd9c95ae1a"} {
				go func() { results <- f.activate(ctx, op) }()
			}
			good, denied := <-results, <-results
			if good.err != nil {
				good, denied = denied, good
			}
			if good.err != nil || !errors.Is(denied.err, ErrInvalidCode) || denied.cookie != "" {
				t.Fatalf("concurrent role activations: %v, %v", good.err, denied.err)
			}
			state, err := az.New(f.pool).MyPermissions(ctx, good.cookie)
			if err != nil || len(state.Roles) != len(tc.roles) || slices.Contains(state.Permissions, az.AssignmentGrant) {
				t.Fatalf("invalid roles on activated session: %v, %v", state.Roles, err)
			}
			var roles []string
			err = f.pool.QueryRow(ctx, `SELECT array_agg(a.role_id ORDER BY a.role_id COLLATE "C") FROM role_assignments a
				JOIN audit_events e ON e.role_assignment_id=a.id AND e.operation='role.granted'
				JOIN audit_events used USING(correlation_id)
				WHERE a.user_id=$1 AND a.revoked_at IS NULL AND a.granted_by=$2 AND e.actor_id=$2 AND e.reason=$3
				AND used.operation='invitation.used' AND used.invitation_id=$4 AND used.target_user_id=$1`,
				good.userID, f.creator, approvalReason, f.item.ID).Scan(&roles)
			if err != nil || !slices.Equal(roles, tc.roles) {
				t.Fatalf("activation audit grants: %v, %v", roles, err)
			}
		})
	}
}

func TestRoleInvitationRejectsReplacedOriginalGrants(t *testing.T) {
	for _, role := range []string{"membership_admin", "activity_admin", "access_admin"} {
		t.Run(role, func(t *testing.T) {
			ctx := t.Context()
			f := prepareMemberActivation(t, "operations_admin")
			f.grantBackup(t)
			var grant string
			if err := f.pool.QueryRow(ctx, `SELECT id::text FROM role_assignments WHERE user_id=$1 AND role_id=$2 AND revoked_at IS NULL`, f.creator, role).Scan(&grant); err != nil {
				t.Fatal(err)
			}
			svc := az.New(f.pool)
			if _, err := svc.Operate(ctx, az.Operation{Action: "revoke", AssignmentID: grant, Operator: "staff", Reason: "Term ended"}); err != nil {
				t.Fatal(err)
			}
			f.assertUnconsumed(t, f.activate(ctx, memberOperation), ErrInvalidCode)
			if _, err := svc.GrantBundle(ctx, az.Operation{Action: "grant-bundle", UserID: f.creator, Bundle: "full_admin", Operator: "staff", Reason: "New authorization"}); err != nil {
				t.Fatal(err)
			}
			f.assertUnconsumed(t, f.activate(ctx, memberOperation), ErrInvalidCode)
		})
	}
}
