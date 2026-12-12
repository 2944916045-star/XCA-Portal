//go:build integration

package authorization_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/jackc/pgx/v5"
)

func TestConcurrentMemberWritesCompareTheLockedVersion(t *testing.T) {
	for _, pair := range [][2]az.Permission{
		{az.MembershipManage, az.MembershipManage}, {az.DepartmentManage, az.DepartmentManage},
		{az.DepartmentManage, az.MembershipManage}, {az.MembershipManage, az.DepartmentManage},
	} {
		t.Run(string(pair[0])+" then "+string(pair[1]), func(t *testing.T) {
			f := setupMemberWrites(t)
			_, first, _ := f.memberAdmin(t, "first-manager")
			_, second, _ := f.memberAdmin(t, "second-manager")
			target, session := f.user(t, "managed", true)
			entered, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			change := func(tx az.WriteTx, permission az.Permission, state, department string) error {
				if permission == az.MembershipManage {
					return changeStatus(tx, target, 2, state)
				}
				return tx.ChangeDepartments(target, az.DepartmentChange{Version: 2, Departments: []string{department}, Reason: "select department"})
			}
			winner := async(func() error {
				return f.memberWrite(first, pair[0], []string{target}, func(tx az.WriteTx) error {
					if err := change(tx, pair[0], "suspended", "ai"); err != nil {
						return err
					}
					close(entered)
					<-release
					return nil
				})
			})
			select {
			case <-entered:
			case err := <-winner:
				t.Fatalf("first writer missed barrier: %v", err)
			case <-f.ctx.Done():
				t.Fatal(f.ctx.Err())
			}
			stale := async(func() error {
				return f.memberWrite(second, pair[1], []string{target}, func(tx az.WriteTx) error {
					return change(tx, pair[1], "left", "hardware")
				})
			})
			f.waitForLockWaiters(t, 1)
			resume()
			check(t, <-winner, nil)
			check(t, <-stale, az.ErrMemberConflict)
			m, err := account.New(f.db).Membership(f.ctx, session)
			check(t, err, nil)
			if m == nil {
				t.Fatal("lost target membership")
			}
			if pair[0] == az.MembershipManage {
				if m.Status != "suspended" || len(m.Departments) != 0 {
					t.Fatalf("stale writer overwrote the suspension: %+v", m)
				}
			} else if m.Status != "active" || len(m.Departments) != 1 || m.Departments[0].Slug != "ai" {
				t.Fatalf("stale writer overwrote the selection: %+v", m)
			}
		})
	}
}

func TestMemberWriteCannotExtendEarlierProofExpiry(t *testing.T) {
	f := setup(t)
	actor, token, _ := f.memberAdmin(t, "manager")
	first, _ := f.user(t, "first", true)
	second, _ := f.user(t, "second", true)
	var deadline time.Time
	f.service = az.NewWithProof(f.db, func(ctx context.Context, tx pgx.Tx, _ []byte, proof, purpose, binding string) (time.Time, error) {
		if purpose != az.MembershipStatusPurpose || proof != binding {
			return time.Time{}, az.ErrStepUp
		}
		if deadline.IsZero() {
			err := tx.QueryRow(ctx, `SELECT clock_timestamp()+interval '100 milliseconds'`).Scan(&deadline)
			return deadline, err
		}
		return deadline.Add(time.Hour), nil
	})
	err := f.memberWrite(token, az.MembershipManage, []string{first, second}, func(tx az.WriteTx) error {
		for _, id := range []string{first, second} {
			if err := changeStatus(tx, id, 2, "suspended"); err != nil {
				return err
			}
		}
		_, err := f.db.Exec(f.ctx, `SELECT pg_sleep_until($1::timestamptz)`, deadline)
		return err
	})
	check(t, err, az.ErrStepUp)
	var events int
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE actor_id=$1 AND domain='membership'`, actor).Scan(&events), nil)
	if events != 0 || f.status(t, token, first) != "active" || f.status(t, token, second) != "active" {
		t.Fatal("an expired proof committed business state or audit history")
	}
}
