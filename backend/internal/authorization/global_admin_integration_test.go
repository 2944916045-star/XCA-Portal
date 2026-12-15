//go:build integration

package authorization_test

import (
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func (f fixture) activeAssignment(t *testing.T, user string, role az.Role) string {
	t.Helper()
	var id string
	check(t, f.db.QueryRow(f.ctx, `SELECT id::text FROM role_assignments
		WHERE user_id=$1 AND role_id=$2 AND revoked_at IS NULL`, user, role).Scan(&id), nil)
	return id
}

func TestLastFullAdministratorCannotLoseAnyPrerequisite(t *testing.T) {
	f := setupMemberWrites(t)
	admin, token := f.user(t, "only-admin", false)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	_, manager, _ := f.memberAdmin(t, "membership-manager")
	for _, role := range []az.Role{az.MembershipAdmin, az.ActivityAdmin, az.AccessAdmin} {
		id := f.activeAssignment(t, admin, role)
		result, err := f.op("revoke", "", id, "")
		check(t, err, az.ErrLastAdmin)
		if result.ID != "" {
			t.Fatal("denied revocation returned an assignment")
		}
	}
	_, err = f.op("disable-account", admin, "", "")
	check(t, err, az.ErrLastAdmin)
	for _, next := range []string{"left", "suspended"} {
		err = f.memberWrite(manager, az.MembershipManage, []string{admin}, func(tx az.WriteTx) error {
			return changeStatus(tx, admin, 2, next)
		})
		check(t, err, az.ErrLastAdmin)
		check(t, account.New(f.db).SetMembershipStatus(f.ctx, admin, next), account.ErrInvalidTransition)
	}
	var pristine bool
	check(t, f.db.QueryRow(f.ctx, `SELECT status='active' AND version=2
		AND (SELECT count(*)=2 FROM membership_status_history WHERE user_id=$1)
		AND (SELECT count(*)=5 FROM audit_events WHERE target_user_id=$1)
		FROM memberships WHERE user_id=$1`, admin).Scan(&pristine), nil)
	state, err := f.service.MyPermissions(f.ctx, token)
	check(t, err, nil)
	if !pristine || len(state.Roles) != 3 || !slices.Contains(state.Permissions, az.AssignmentGrant) {
		t.Fatalf("denied administrator changes affected state or audit: %+v", state)
	}
}

func TestRevokingEitherOrdinaryRolePermanentlyEndsAccess(t *testing.T) {
	f := setup(t)
	admin, _ := f.user(t, "global-admin", false)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	for _, role := range []az.Role{az.MembershipAdmin, az.ActivityAdmin} {
		t.Run(string(role), func(t *testing.T) {
			user, token := f.user(t, "holder-"+string(role), true)
			_, err := f.bundle(user, "full_admin")
			check(t, err, nil)
			ordinary := f.activeAssignment(t, user, role)
			access := f.activeAssignment(t, user, az.AccessAdmin)
			_, err = f.op("revoke", "", ordinary, "")
			check(t, err, nil)
			state, err := f.service.MyPermissions(f.ctx, token)
			check(t, err, nil)
			if len(state.Roles) != 1 || state.Roles[0].Role == role || state.Roles[0].Role == az.AccessAdmin {
				t.Fatalf("revocation retained access or removed an unrelated role: %+v", state)
			}
			var audited bool
			check(t, f.db.QueryRow(f.ctx, `SELECT count(*)=2 AND count(DISTINCT correlation_id)=1
				AND count(DISTINCT role_assignment_id)=2 AND bool_and(actor_source='cli' AND operator='local test operator'
				AND reason='isolated integration test') FROM audit_events WHERE operation='role.revoked' AND role_assignment_id IN ($1,$2)`,
				ordinary, access).Scan(&audited), nil)
			if !audited {
				t.Fatal("linked loss of role management did not retain per-role attribution and correlation")
			}
			_, err = f.op("grant", user, "", role)
			check(t, err, nil)
			state, err = f.service.MyPermissions(f.ctx, token)
			check(t, err, nil)
			if len(state.Roles) != 2 || slices.Contains(state.Permissions, az.AssignmentGrant) {
				t.Fatalf("ordinary regrant restored management authority: %+v", state)
			}
			_, err = f.service.Catalog(f.ctx, token)
			check(t, err, az.ErrForbidden)
			granted, err := f.bundle(user, "full_admin")
			check(t, err, nil)
			if len(granted) != 1 || granted[0].Role != az.AccessAdmin || granted[0].ID == access || !granted[0].Effective {
				t.Fatalf("explicit full delegation did not create new access: %+v", granted)
			}
		})
	}
}

func TestAccessRevocationAuditFailureRollsBackOrdinaryRevocation(t *testing.T) {
	f := setup(t)
	admin, _ := f.user(t, "first-operator", false)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	target, token := f.user(t, "managed", true)
	_, err = f.bundle(target, "full_admin")
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `CREATE FUNCTION reject_access_revocation() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'isolated failure'; END $$;
		CREATE TRIGGER reject_access_revocation BEFORE INSERT ON audit_events FOR EACH ROW
		WHEN (NEW.operation='role.revoked' AND NEW.role_id='access_admin') EXECUTE FUNCTION reject_access_revocation()`)
	check(t, err, nil)
	ordinary := f.activeAssignment(t, target, az.ActivityAdmin)
	_, err = f.op("revoke", "", ordinary, "")
	check(t, err, az.ErrUnavailable)
	var revoked int
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE operation='role.revoked'`).Scan(&revoked), nil)
	state, err := f.service.MyPermissions(f.ctx, token)
	check(t, err, nil)
	if revoked != 0 || len(state.Roles) != 3 || !slices.Contains(state.Permissions, az.AssignmentGrant) {
		t.Fatalf("failed audit committed partial revocation: events=%d, state=%+v", revoked, state)
	}
}

func TestFullAdministratorMembershipLossAndRestoration(t *testing.T) {
	f := setupMemberWrites(t)
	admin, token := f.user(t, "global-admin", false)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	for _, next := range []string{"suspended", "left"} {
		user, session := f.user(t, "managed-"+next, true)
		_, err := f.bundle(user, "full_admin")
		check(t, err, nil)
		check(t, f.memberWrite(token, az.MembershipManage, []string{user}, func(tx az.WriteTx) error {
			return changeStatus(tx, user, 2, next)
		}), nil)
		var ended bool
		check(t, f.db.QueryRow(f.ctx, `SELECT count(DISTINCT c.role_id)=3 AND count(DISTINCT c.correlation_id)=1
			FROM audit_events p JOIN audit_events c ON c.upstream_event_id=p.id AND c.correlation_id=p.correlation_id
			WHERE p.operation='membership.status_changed' AND p.target_user_id=$1 AND p.actor_id=$2 AND p.after_state=$3
			AND c.operation='role.revoked'`, user, admin, next).Scan(&ended), nil)
		if !ended {
			t.Fatalf("membership %s did not end and audit all three roles", next)
		}
		accounts := account.New(f.db)
		if next == "left" {
			check(t, accounts.SetMembershipStatus(f.ctx, user, "pending"), nil)
		}
		check(t, accounts.SetMembershipStatus(f.ctx, user, "active"), nil)
		state, err := f.service.MyPermissions(f.ctx, session)
		check(t, err, nil)
		if len(state.Roles) != 0 || len(state.Permissions) != 0 {
			t.Fatalf("membership restoration restored old authority: %+v", state)
		}
	}
}

func TestConcurrentMembershipLossAndOrdinaryRevocationKeepOneFullAdministrator(t *testing.T) {
	for _, memberFirst := range []bool{true, false} {
		name := "revocation first"
		if memberFirst {
			name = "suspension first"
		}
		t.Run(name, func(t *testing.T) {
			f := setupMemberWrites(t)
			admin, token := f.user(t, "global-admin", false)
			_, err := f.op("bootstrap", admin, "", "")
			check(t, err, nil)
			other, otherToken := f.user(t, "second-admin", true)
			_, err = f.bundle(other, "full_admin")
			check(t, err, nil)
			ordinary := f.activeAssignment(t, admin, az.MembershipAdmin)
			revoke := func() error { _, err := f.op("revoke", "", ordinary, ""); return err }
			if memberFirst {
				barrier := f.barrier(t, `SELECT user_id FROM memberships WHERE user_id=$1 FOR UPDATE`, other)
				first := async(func() error { return f.suspend(token, other, nil) })
				f.waitForLockWaiters(t, 1)
				second := async(revoke)
				f.waitForLockWaiters(t, 2)
				check(t, barrier.Commit(f.ctx), nil)
				check(t, <-first, nil)
				check(t, <-second, az.ErrLastAdmin)
			} else {
				barrier := f.barrier(t, `SELECT id FROM role_assignments WHERE id=$1 FOR UPDATE`, ordinary)
				first := async(revoke)
				f.waitForLockWaiters(t, 1)
				second := async(func() error { return account.New(f.db).SetMembershipStatus(f.ctx, other, "left") })
				f.waitForLockWaiters(t, 2)
				// The trusted path must wait on the directory before locking the surviving administrator.
				// 受信任路径应先等待目录锁，不得提前锁定另一位全局管理员。
				_, err = f.db.Exec(f.ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT`, other)
				check(t, err, nil)
				check(t, barrier.Commit(f.ctx), nil)
				check(t, <-first, nil)
				check(t, <-second, account.ErrInvalidTransition)
			}
			for _, row := range []struct {
				token string
				full  bool
			}{{token, memberFirst}, {otherToken, !memberFirst}} {
				state, err := f.service.MyPermissions(f.ctx, row.token)
				check(t, err, nil)
				if slices.Contains(state.Permissions, az.AssignmentGrant) != row.full {
					t.Fatalf("wrong surviving administrator: %+v", state)
				}
			}
		})
	}
}
