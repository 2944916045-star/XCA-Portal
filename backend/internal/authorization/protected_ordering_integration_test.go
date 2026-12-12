//go:build integration

package authorization_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/jackc/pgx/v5"
)

func async(work func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- work() }()
	return done
}

func (f fixture) barrier(t *testing.T, query string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := f.db.Begin(f.ctx)
	check(t, err, nil)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(f.ctx, query, args...)
	check(t, err, nil)
	return tx
}

// Each fixture has a private database so no other test can satisfy this barrier.
// 每个用例使用独立数据库，其他测试的等待不会触发此屏障。
func (f fixture) waitForLockWaiters(t *testing.T, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var count int
		err := f.db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()
			AND wait_event_type='Lock' AND cardinality(pg_blocking_pids(pid))>0`).Scan(&count)
		check(t, err, nil)
		if count >= want {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("only %d of %d transactions reached a lock wait", count, want)
		}
	}
}

type transition struct {
	name    string
	barrier string
	want    error
	change  func(fixture, string, string, string) error
}

var transitions = []transition{
	{"role revocation", `SELECT id FROM role_assignments WHERE user_id=$1 FOR UPDATE`, az.ErrForbidden,
		func(f fixture, _, _, role string) error { _, err := f.op("revoke", "", role, ""); return err }},
	{"membership suspension", `SELECT user_id FROM memberships WHERE user_id=$1 FOR UPDATE`, az.ErrForbidden,
		func(f fixture, user, _, _ string) error {
			return account.New(f.db).SetMembershipStatus(f.ctx, user, "suspended")
		}},
	{"account disable", `SELECT id FROM sessions WHERE user_id=$1 FOR UPDATE`, az.ErrUnauthenticated,
		func(f fixture, user, _, _ string) error { _, err := f.op("disable-account", user, "", ""); return err }},
}

func (f fixture) suspend(token, target string, work func(az.WriteTx) error) error {
	_, err := az.WithAuthorizedWrite(f.ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(tx az.WriteTx) (bool, error) {
		if err := changeStatus(tx, target, 2, "suspended"); err != nil {
			return false, err
		}
		if work != nil {
			return true, work(tx)
		}
		return true, nil
	})
	return err
}

func TestProtectedWriteOrdersWithLifecycle(t *testing.T) {
	for _, change := range transitions {
		t.Run(change.name+" first", func(t *testing.T) {
			f := setupMemberWrites(t)
			actor, token, role := f.memberAdmin(t, "manager")
			target, targetToken := f.user(t, "target", true)
			barrier := f.barrier(t, change.barrier, actor)
			changed := async(func() error { return change.change(f, actor, token, role.ID) })
			f.waitForLockWaiters(t, 1)
			written := async(func() error { return f.suspend(token, target, nil) })
			f.waitForLockWaiters(t, 2)
			check(t, barrier.Commit(f.ctx), nil)
			check(t, <-changed, nil)
			check(t, <-written, change.want)
			m, err := account.New(f.db).Membership(f.ctx, targetToken)
			check(t, err, nil)
			if m == nil || m.Status != "active" {
				t.Fatalf("denied work changed target membership: %v", m)
			}
		})
	}
	logout := transition{name: "session revocation", want: az.ErrUnauthenticated, change: func(f fixture, _, token, _ string) error {
		return session.NewSessions(f.db, time.Hour).Revoke(f.ctx, token)
	}}
	for _, change := range append([]transition{logout}, transitions...) {
		t.Run("write before "+change.name, func(t *testing.T) {
			f := setupMemberWrites(t)
			actor, token, role := f.memberAdmin(t, "manager")
			target, targetToken := f.user(t, "target", true)
			entered, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			written := async(func() error {
				return f.suspend(token, target, func(az.WriteTx) error { close(entered); <-release; return nil })
			})
			select {
			case <-entered:
			case err := <-written:
				t.Fatalf("write did not reach barrier: %v", err)
			case <-f.ctx.Done():
				t.Fatal(f.ctx.Err())
			}
			changed := async(func() error { return change.change(f, actor, token, role.ID) })
			f.waitForLockWaiters(t, 1)
			resume()
			check(t, <-written, nil)
			check(t, <-changed, nil)
			check(t, f.suspend(token, target, nil), change.want)
			m, err := account.New(f.db).Membership(f.ctx, targetToken)
			check(t, err, nil)
			if m == nil || m.Status != "suspended" {
				t.Fatalf("serialized write disappeared: %v", m)
			}
		})
	}
}

func TestOppositeActorsLockByAccountNotByOperation(t *testing.T) {
	f := setup(t)
	low, a, _ := f.memberAdmin(t, "first")
	high, b, _ := f.memberAdmin(t, "second")
	if low > high {
		low, high, a, b = high, low, b, a
	}
	barrier := f.barrier(t, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, low)
	assign := func(token, target string) error {
		_, err := az.WithAuthorizedWrite(f.ctx, f.service, token, az.DepartmentManage, az.Global(), []string{target}, func(tx az.WriteTx) (bool, error) {
			return true, tx.ChangeDepartments(target, az.DepartmentChange{Version: 2, Departments: []string{"ai"}, Reason: "assign department"})
		})
		return err
	}
	one := async(func() error { return assign(b, low) })
	f.waitForLockWaiters(t, 1)
	// A writer waiting on the lower target must not already hold its higher actor account.
	// 等待较小目标 UUID 的写入不能先持有较大 UUID 的操作者账户锁。
	_, err := f.db.Exec(f.ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT`, high)
	check(t, err, nil)
	two := async(func() error { return assign(a, high) })
	f.waitForLockWaiters(t, 2)
	check(t, barrier.Commit(f.ctx), nil)
	check(t, <-one, nil)
	check(t, <-two, nil)
	for _, token := range []string{a, b} {
		m, err := account.New(f.db).Membership(f.ctx, token)
		check(t, err, nil)
		if m == nil || len(m.Departments) != 1 || m.Departments[0].Slug != "ai" {
			t.Fatalf("department assignment missing: %v", m)
		}
	}
}
