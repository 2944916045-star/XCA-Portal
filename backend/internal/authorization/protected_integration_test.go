//go:build integration

package authorization_test

import (
	"context"
	"errors"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func (f fixture) memberAdmin(t *testing.T, name string) (string, string, az.Assignment) {
	t.Helper()
	id, token := f.user(t, name, true)
	role, err := f.op("grant", id, "", az.MembershipAdmin)
	check(t, err, nil)
	return id, token, role
}

func (f fixture) status(t *testing.T, token, target string) string {
	t.Helper()
	status, err := az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (string, error) {
		return tx.MembershipStatus(target)
	})
	check(t, err, nil)
	return status
}

func TestProtectedMembershipWork(t *testing.T) {
	f := setupMemberWrites(t)
	_, token, _ := f.memberAdmin(t, "manager")
	target, _ := f.user(t, "target", true)
	_, denied := f.user(t, "ordinary", true)
	for _, row := range []struct {
		token string
		scope az.Scope
		want  error
	}{
		{"", az.Global(), az.ErrUnauthenticated}, {denied, az.Global(), az.ErrForbidden},
		{token, az.Scope{Type: "department"}, az.ErrForbidden},
	} {
		_, err := az.WithAuthorizedWrite(f.ctx, f.service, row.token, az.MembershipManage, row.scope, []string{target}, func(tx az.WriteTx) (int, error) {
			t.Fatal("denied work was invoked")
			return 0, nil
		})
		check(t, err, row.want)
	}
	var retained az.WriteTx
	status, err := az.WithAuthorizedWrite(f.ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(tx az.WriteTx) (string, error) {
		retained = tx
		if err := changeStatus(tx, target, 2, "suspended"); err != nil {
			return "", err
		}
		return tx.MembershipStatus(target)
	})
	check(t, err, nil)
	if status != "suspended" || f.status(t, token, target) != "suspended" {
		t.Fatal("writer and committed reader must see the same membership change")
	}
	check(t, changeStatus(retained, target, 3, "active"), az.ErrUnavailable)
	for _, row := range []struct {
		permission az.Permission
		targets    []string
	}{{az.MembershipRead, []string{target}}, {az.DepartmentManage, []string{target}}, {az.MembershipManage, nil}} {
		_, err := az.WithAuthorizedWrite(f.ctx, f.service, token, row.permission, az.Global(), row.targets, func(tx az.WriteTx) (int, error) {
			return 0, changeStatus(tx, target, 3, "active")
		})
		check(t, err, az.ErrForbidden)
	}
}

func TestProtectedWriteDiscardsUncommittedResults(t *testing.T) {
	f := setupMemberWrites(t)
	actor, token, _ := f.memberAdmin(t, "rollback")
	target, _ := f.user(t, "pending-change", true)
	for _, row := range []struct {
		name string
		want error
	}{
		{"domain error", account.ErrInvalidTransition}, {"cancel", az.ErrUnavailable}, {"final permission", az.ErrForbidden},
	} {
		t.Run(row.name, func(t *testing.T) {
			if row.name == "final permission" {
				// Model a domain side effect that invalidates the actor after authorization.
				// 模拟业务联动在授权核验后使操作者失去权限。
				_, err := f.db.Exec(f.ctx, `CREATE FUNCTION suspend_actor() RETURNS trigger LANGUAGE plpgsql AS $$
					BEGIN UPDATE memberships SET status='suspended'
					WHERE user_id=current_setting('xca.actor_id')::uuid AND user_id<>NEW.user_id; RETURN NULL; END $$;
					CREATE TRIGGER suspend_actor AFTER UPDATE OF status ON memberships FOR EACH ROW EXECUTE FUNCTION suspend_actor()`)
				check(t, err, nil)
			}
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			result, err := az.WithAuthorizedWrite(ctx, f.service, token, az.MembershipManage, az.Global(), []string{actor, target}, func(tx az.WriteTx) (string, error) {
				if err := changeStatus(tx, target, 2, "suspended"); err != nil {
					return "", err
				}
				switch row.name {
				case "domain error":
					return "uncommitted", changeStatus(tx, target, 3, "pending")
				case "cancel":
					cancel()
					return "uncommitted", nil
				default:
					return "uncommitted", nil
				}
			})
			if result != "" || !errors.Is(err, row.want) || f.status(t, token, target) != "active" {
				t.Fatalf("rolled back result=%q error=%v", result, err)
			}
		})
	}
}

func TestProtectedDatabaseFailuresRollBack(t *testing.T) {
	f := setupMemberWrites(t)
	_, token, _ := f.memberAdmin(t, "manager")
	target, _ := f.user(t, "target", true)
	_, err := f.db.Exec(f.ctx, `CREATE FUNCTION reject_membership_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'isolated commit failure'; END; $$;
		CREATE CONSTRAINT TRIGGER reject_membership_commit AFTER INSERT ON membership_status_history
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_membership_commit()`)
	check(t, err, nil)
	result, err := az.WithAuthorizedWrite(f.ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(tx az.WriteTx) (string, error) {
		if err := changeStatus(tx, target, 2, "suspended"); err != nil {
			return "", err
		}
		return tx.MembershipStatus(target)
	})
	check(t, err, az.ErrUnavailable)
	if result != "" || f.status(t, token, target) != "active" {
		t.Fatal("commit failure returned uncommitted state")
	}
	_, err = f.db.Exec(f.ctx, `ALTER TABLE role_permissions RENAME TO unavailable_role_permissions`)
	check(t, err, nil)
	_, err = az.WithAuthorizedWrite(f.ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(az.WriteTx) (bool, error) {
		t.Fatal("unavailable authorization directory entered protected work")
		return false, nil
	})
	check(t, err, az.ErrUnavailable)
}
