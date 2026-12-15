//go:build integration

package authorization_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/jackc/pgx/v5"
)

func TestProtectedReadUsesOneSnapshot(t *testing.T) {
	f := setup(t)
	_, token, role := f.memberAdmin(t, "reader")
	target, targetToken := f.user(t, "target", true)
	entered, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	type pair struct{ first, second string }
	var result pair
	var retained az.ReadTx
	read := async(func() error {
		var err error
		result, err = az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (pair, error) {
			retained = tx
			first, err := tx.MembershipStatus(target)
			if err != nil {
				return pair{}, err
			}
			close(entered)
			<-release
			second, err := tx.MembershipStatus(target)
			return pair{first, second}, err
		})
		return err
	})
	select {
	case <-entered:
	case err := <-read:
		t.Fatalf("read did not reach snapshot barrier: %v", err)
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
	_, err := f.op("revoke", "", role.ID, "")
	check(t, err, nil)
	check(t, account.New(f.db).SetMembershipStatus(f.ctx, target, "suspended"), nil)
	resume()
	check(t, <-read, nil)
	if result != (pair{"active", "active"}) {
		t.Fatalf("mixed authorization and data snapshots: %v", result)
	}
	_, err = retained.MembershipStatus(target)
	check(t, err, az.ErrUnavailable)
	_, err = az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (string, error) {
		return tx.MembershipStatus(target)
	})
	check(t, err, az.ErrForbidden)
	m, err := account.New(f.db).Membership(f.ctx, targetToken)
	check(t, err, nil)
	if m == nil || m.Status != "suspended" {
		t.Fatalf("writer did not commit independently of the read: %v", m)
	}
}

func TestSessionExpiryFencesProtectedWork(t *testing.T) {
	for _, phase := range []string{"session lock", "write", "read"} {
		t.Run(phase, func(t *testing.T) {
			f := setupMemberWrites(t)
			actor, token, _ := f.memberAdmin(t, "short-lived")
			target, targetToken := f.user(t, "target", true)
			entered, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			var barrier pgx.Tx
			if phase != "read" {
				barrier = f.barrier(t, `SELECT id FROM sessions WHERE user_id=$1 FOR UPDATE`, actor)
			} else {
				_, err := f.db.Exec(f.ctx, `UPDATE sessions SET expires_at=clock_timestamp()+interval '2 seconds' WHERE user_id=$1`, actor)
				check(t, err, nil)
			}
			var result string
			done := async(func() error {
				var err error
				if phase == "read" {
					result, err = az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (string, error) {
						status, err := tx.MembershipStatus(target)
						close(entered)
						<-release
						return status, err
					})
				} else {
					result, err = az.WithAuthorizedWrite(f.ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(tx az.WriteTx) (string, error) {
						err := changeStatus(tx, target, 2, "suspended")
						close(entered)
						<-release
						return "suspended", err
					})
				}
				return err
			})
			if barrier != nil {
				f.waitForLockWaiters(t, 1)
				_, err := barrier.Exec(f.ctx, `UPDATE sessions SET expires_at=clock_timestamp()+make_interval(secs=>$2) WHERE user_id=$1`, actor, map[string]float64{"write": 2, "session lock": 0.05}[phase])
				check(t, err, nil)
				if phase == "session lock" {
					_, err = barrier.Exec(f.ctx, `SELECT pg_sleep_until(expires_at) FROM sessions WHERE user_id=$1`, actor)
					check(t, err, nil)
				}
				check(t, barrier.Commit(f.ctx), nil)
			}
			if phase != "session lock" {
				select {
				case <-entered:
				case err := <-done:
					t.Fatalf("work did not start before expiry: %v", err)
				case <-f.ctx.Done():
					t.Fatal(f.ctx.Err())
				}
				_, err := f.db.Exec(f.ctx, `SELECT pg_sleep_until(expires_at) FROM sessions WHERE user_id=$1`, actor)
				check(t, err, nil)
			}
			resume()
			check(t, <-done, az.ErrUnauthenticated)
			if phase == "session lock" {
				select {
				case <-entered:
					t.Fatal("expired session entered the write callback")
				default:
				}
			}
			m, err := account.New(f.db).Membership(f.ctx, targetToken)
			check(t, err, nil)
			if result != "" || m == nil || m.Status != "active" {
				t.Fatalf("expiry returned private data or committed business state: %q, %v", result, m)
			}
		})
	}
}

func TestDirectoryLockCoversMembershipButNotDepartmentChanges(t *testing.T) {
	f := setupMemberWrites(t)
	admin, adminToken := f.user(t, "access", false)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	_, token, _ := f.memberAdmin(t, "manager")
	target, _ := f.user(t, "target", true)
	other, _ := f.user(t, "not-member", false)
	missing, _, err := session.NewToken()
	check(t, err, nil)
	barrier := f.barrier(t, `SELECT id FROM roles WHERE id='access_admin' FOR UPDATE`)
	ctx, cancel := context.WithTimeout(f.ctx, 3*time.Second)
	defer cancel()
	proof := func(context.Context, pgx.Tx, []byte, string, string, string) (time.Time, error) {
		return time.Time{}, errors.New("ineligible requests must not consume proof")
	}
	for _, row := range []struct {
		token, target string
		want          error
	}{
		{missing, target, az.ErrUnauthenticated}, {token, target, az.ErrForbidden}, {adminToken, admin, az.ErrForbidden},
		{adminToken, other, az.ErrConflict}, {adminToken, "invalid", az.ErrInvalid},
	} {
		intent := az.Intent{Purpose: "rbac_grant", UserID: row.target, Role: az.MembershipAdmin, Scope: az.Global()}
		_, err := f.service.WebChange(ctx, row.token, intent, missing, "isolated preflight", proof)
		check(t, err, row.want)
	}
	blocked := async(func() error { return f.suspend(token, target, nil) })
	f.waitForLockWaiters(t, 1)
	_, err = az.WithAuthorizedWrite(ctx, f.service, token, az.DepartmentManage, az.Global(), []string{target}, func(tx az.WriteTx) (bool, error) {
		return true, tx.ChangeDepartments(target, az.DepartmentChange{Version: 2, Departments: []string{"ai"}, Reason: "reviewed"})
	})
	check(t, err, nil)
	check(t, barrier.Commit(f.ctx), nil)
	check(t, <-blocked, az.ErrMemberConflict)
	if f.status(t, token, target) != "active" {
		t.Fatal("a stale status write overwrote the department change")
	}
}

func TestWebChangeRechecksAuthorityAfterDirectoryWait(t *testing.T) {
	f := setup(t)
	admin, token := f.user(t, "original", false)
	backup, _ := f.user(t, "backup", true)
	target, targetToken := f.user(t, "target", true)
	role, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	_, err = f.bundle(backup, "full_admin")
	check(t, err, nil)
	proof, _, err := session.NewToken()
	check(t, err, nil)
	barrier := f.barrier(t, `SELECT id FROM role_assignments WHERE id=$1 FOR UPDATE`, role.ID)
	revoke := async(func() error { _, err := f.op("revoke", "", role.ID, ""); return err })
	f.waitForLockWaiters(t, 1)
	grant := async(func() error {
		intent := az.Intent{Purpose: "rbac_grant", Role: az.MembershipAdmin, UserID: target, Scope: az.Global()}
		_, err := f.service.WebChange(f.ctx, token, intent, proof, "isolated preflight", func(context.Context, pgx.Tx, []byte, string, string, string) (time.Time, error) {
			return time.Time{}, errors.New("revoked authorization reached proof consumption")
		})
		return err
	})
	f.waitForLockWaiters(t, 2)
	check(t, barrier.Commit(f.ctx), nil)
	check(t, <-revoke, nil)
	check(t, <-grant, az.ErrForbidden)
	permissions, err := f.service.MyPermissions(f.ctx, targetToken)
	check(t, err, nil)
	if len(permissions.Roles) != 0 {
		t.Fatal("target gained a role after the actor's revocation")
	}
}

func TestCancelledLockWaitReturnsWithoutMutating(t *testing.T) {
	f := setupMemberWrites(t)
	actor, token, _ := f.memberAdmin(t, "manager")
	target, _ := f.user(t, "target", true)
	barrier := f.barrier(t, `SELECT id FROM sessions WHERE user_id=$1 FOR UPDATE`, actor)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := async(func() error {
		_, err := az.WithAuthorizedWrite(ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(tx az.WriteTx) (bool, error) {
			return true, changeStatus(tx, target, 2, "suspended")
		})
		return err
	})
	f.waitForLockWaiters(t, 1)
	cancel()
	select {
	case err := <-done:
		check(t, err, az.ErrUnavailable)
	case <-f.ctx.Done():
		t.Fatal("canceled writer remained blocked")
	}
	check(t, barrier.Commit(f.ctx), nil)
	if f.status(t, token, target) != "active" {
		t.Fatal("canceled lock waiter changed membership")
	}
	check(t, f.suspend(token, target, nil), nil)
}
