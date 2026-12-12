//go:build integration

package authorization_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func (f fixture) memberDetail(token, id string) (az.MemberDetail, error) {
	return az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (az.MemberDetail, error) {
		return tx.Member(id)
	})
}

func TestMemberDetailReadsCurrentAndHistoricalAffiliationsOnOneSnapshot(t *testing.T) {
	f := setup(t)
	_, token, _ := f.memberAdmin(t, "manager")
	id, _ := f.user(t, "target", true)
	members := account.New(f.db)
	check(t, members.SetDepartmentAssignment(f.ctx, id, "hardware", true), nil)
	check(t, members.SetDepartmentAssignment(f.ctx, id, "ai", true), nil)
	before, err := az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (az.MemberDetail, error) {
		page, err := tx.Members(az.MemberFilter{Q: id, Limit: 1})
		check(t, err, nil)
		if len(page.Members) != 1 || page.Members[0].Version != 4 || page.Members[0].MembershipStatus != "active" {
			t.Fatalf("expected the two current affiliations in the read snapshot: %+v", page)
		}
		check(t, members.SetMembershipStatus(f.ctx, id, "left"), nil)
		return tx.Member(strings.ToUpper(id))
	})
	check(t, err, nil)
	if before.Version != 4 || before.MembershipStatus != "active" || before.JoinedAt == nil ||
		!slices.Equal(before.DepartmentSlugs, []string{"ai", "hardware"}) || len(before.StatusHistory) != 2 || len(before.DepartmentHistory) != 2 ||
		before.DepartmentHistory[0].DepartmentSlug != "ai" || before.DepartmentHistory[0].EndedAt != nil || before.DepartmentHistory[1].EndedAt != nil ||
		before.StatusHistory[0].Status != "active" || before.StatusHistory[0].PreviousStatus == nil || *before.StatusHistory[0].PreviousStatus != "pending" ||
		before.StatusHistory[1].Status != "pending" || before.StatusHistory[1].PreviousStatus != nil {
		t.Fatalf("member detail mixed snapshots or lost history: %+v", before)
	}
	after, err := f.memberDetail(token, id)
	check(t, err, nil)
	if after.Version <= before.Version || after.MembershipStatus != "left" || len(after.DepartmentSlugs) != 0 || after.DepartmentSlugs == nil ||
		len(after.StatusHistory) != 3 || after.StatusHistory[0].Status != "left" || len(after.DepartmentHistory) != 2 ||
		after.DepartmentHistory[0].EndedAt == nil || after.DepartmentHistory[1].EndedAt == nil {
		t.Fatalf("new snapshot did not reflect the exit: %+v", after)
	}
}

func TestNonMemberDetailDistinguishesNoMembershipFromMissingAccount(t *testing.T) {
	f := setup(t)
	_, token, _ := f.memberAdmin(t, "manager")
	id, _ := f.user(t, "new-user", false)
	detail, err := f.memberDetail(token, id)
	check(t, err, nil)
	if detail.UserID != id || detail.AccountStatus != "active" || detail.MembershipStatus != "none" || detail.Version != 0 || detail.JoinedAt != nil ||
		detail.DepartmentSlugs == nil || len(detail.DepartmentSlugs) != 0 || detail.StatusHistory == nil || len(detail.StatusHistory) != 0 ||
		detail.DepartmentHistory == nil || len(detail.DepartmentHistory) != 0 {
		t.Fatalf("ambiguous nonmember detail: %+v", detail)
	}
	_, err = f.memberDetail(token, "00000000-0000-0000-0000-000000000000")
	check(t, err, account.ErrAccountNotFound)
	_, err = f.memberDetail(token, "invalid")
	check(t, err, az.ErrInvalid)
}

func TestMemberDetailBoundsEachHistoryIndependently(t *testing.T) {
	f := setup(t)
	_, token, _ := f.memberAdmin(t, "manager")
	id, _ := f.user(t, "archived", false)
	base := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := f.db.Exec(f.ctx, `INSERT INTO memberships(user_id,status,joined_at) VALUES ($1,'active',$2)`, id, base)
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `INSERT INTO membership_status_history(user_id,previous_status,status,changed_at)
		SELECT $1, CASE WHEN i%2=1 THEN 'active' ELSE 'suspended' END, CASE WHEN i%2=1 THEN 'suspended' ELSE 'active' END,
			$2::timestamptz + i*interval '1 day' FROM generate_series(1,52) i`, id, base)
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `INSERT INTO membership_departments(user_id,department_slug,assigned_at,ended_at)
		SELECT $1,'ai',$2::timestamptz + i*interval '1 day', $2::timestamptz + i*interval '1 day' + interval '1 hour'
		FROM generate_series(1,54) i`, id, base)
	check(t, err, nil)
	detail, err := f.memberDetail(token, id)
	check(t, err, nil)
	if len(detail.StatusHistory) != 50 || len(detail.DepartmentHistory) != 50 {
		t.Fatalf("history sizes: status=%d department=%d", len(detail.StatusHistory), len(detail.DepartmentHistory))
	}
	for i := range 50 {
		if !detail.StatusHistory[i].ChangedAt.Equal(base.AddDate(0, 0, 52-i)) || !detail.DepartmentHistory[i].AssignedAt.Equal(base.AddDate(0, 0, 54-i)) {
			t.Fatalf("wrong recent history at %d", i)
		}
	}
}

func TestDetailedMemberReadsCannotBroadenALease(t *testing.T) {
	f := setup(t)
	id, token, _ := f.memberAdmin(t, "manager")
	target, ordinaryToken := f.user(t, "ordinary", true)
	for _, read := range []func(az.ReadTx) error{
		func(tx az.ReadTx) error { _, err := tx.Members(az.MemberFilter{Limit: 1}); return err },
		func(tx az.ReadTx) error { _, err := tx.Member(target); return err },
	} {
		for _, row := range []struct {
			token      string
			permission az.Permission
		}{{ordinaryToken, az.MembershipRead}, {token, az.AuditMembershipRead}} {
			_, err := az.WithAuthorizedRead(f.ctx, f.service, row.token, row.permission, az.Global(), func(tx az.ReadTx) (bool, error) {
				return true, read(tx)
			})
			check(t, err, az.ErrForbidden)
		}
		_, err := az.WithAuthorizedWrite(f.ctx, f.service, token, az.MembershipManage, az.Global(), []string{target}, func(tx az.WriteTx) (bool, error) {
			check(t, read(tx), az.ErrForbidden)
			return true, nil
		})
		check(t, err, az.ErrForbidden)
	}
	var retained az.ReadTx
	detail, err := az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (az.MemberDetail, error) {
		retained = tx
		return tx.Member(id)
	})
	check(t, err, nil)
	_, err = retained.Member(id)
	check(t, err, az.ErrUnavailable)
	_, err = retained.Members(az.MemberFilter{Limit: 1})
	check(t, err, az.ErrUnavailable)
	body, err := json.Marshal(detail)
	check(t, err, nil)
	for _, private := range []string{"manager@example.invalid", "membership_admin", token, `"email"`, `"authentication_method"`, `"roles"`, `"permissions"`, `"sessions"`, `"credentials"`} {
		if strings.Contains(string(body), private) {
			t.Fatal("member detail exposed authentication data or system authorization")
		}
	}
}
