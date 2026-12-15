//go:build integration

package authorization_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestOverviewPermissionMatrixAndCurrentFacts(t *testing.T) {
	f := setup(t)
	access, accessToken := f.user(t, "access", false)
	member, memberToken := f.user(t, "member", true)
	both, bothToken := f.user(t, "both", true)
	_, ordinaryToken := f.user(t, "ordinary", false)
	disabled, _ := f.user(t, "disabled", true)
	former, formerToken := f.user(t, "former", true)
	suspended, _ := f.user(t, "suspended", true)

	_, err := f.op("bootstrap", access, "", "")
	check(t, err, nil)
	_, err = f.bundle(both, "full_admin")
	check(t, err, nil)
	for _, g := range []struct {
		id   string
		role az.Role
	}{{member, az.MembershipAdmin}, {disabled, az.ActivityAdmin}, {former, az.MembershipAdmin}} {
		_, err := f.op("grant", g.id, "", g.role)
		check(t, err, nil)
	}
	_, err = f.op("disable-account", disabled, "", "")
	check(t, err, nil)
	accounts := account.New(f.db)
	for _, id := range []string{member, suspended, former} {
		check(t, accounts.SetDepartmentAssignment(f.ctx, id, "ai", true), nil)
	}
	check(t, accounts.SetDepartmentAssignment(f.ctx, member, "hardware", true), nil)
	check(t, accounts.SetMembershipStatus(f.ctx, suspended, "suspended"), nil)
	check(t, accounts.SetMembershipStatus(f.ctx, former, "left"), nil)
	var pendingIDs []string
	for i := range 6 {
		id, _ := f.user(t, fmt.Sprintf("applicant-%d", i), false)
		check(t, accounts.SetMembershipStatus(f.ctx, id, "pending"), nil)
		pendingIDs = append(pendingIDs, id)
	}

	for _, tc := range []struct {
		name, token      string
		membership, rbac bool
	}{
		{"bootstrap", accessToken, true, true}, {"member", memberToken, true, false}, {"full bundle", bothToken, true, true},
		{"ordinary", ordinaryToken, false, false}, {"former manager", formerToken, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view, err := f.service.Overview(f.ctx, tc.token)
			if tc.membership || tc.rbac {
				check(t, err, nil)
			} else {
				check(t, err, az.ErrForbidden)
			}
			if (view.Membership != nil) != tc.membership || (view.RBAC != nil) != tc.rbac {
				t.Fatalf("wrong visible overview sections: %+v", view)
			}
			if m := view.Membership; m != nil {
				if m.Statuses != (az.MembershipCounts{None: 1, Pending: 6, Active: 4, Suspended: 1, Left: 1}) ||
					m.Departments != (az.DepartmentCounts{AI: 2, Hardware: 1}) {
					t.Fatalf("wrong membership counts: %+v %+v", m.Statuses, m.Departments)
				}
				if len(m.Pending) != 5 || len(m.Recent) != 5 {
					t.Fatalf("expected five pending members and five membership events: %+v", m)
				}
				seen := map[string]bool{}
				for i, p := range m.Pending {
					if !strings.HasPrefix(p.LoginName, "applicant-") || p.MembershipStatus != "pending" || seen[p.UserID] || p.Version != 1 {
						t.Fatalf("unexpected pending member: %+v", p)
					}
					seen[p.UserID] = true
					e := m.Recent[i]
					if e.Domain != audit.Membership || e.Operation != "membership.created" || e.TargetUserID == nil || *e.TargetUserID != pendingIDs[5-i] {
						t.Fatalf("unexpected recent membership event at %d: %+v", i, e)
					}
				}
			}
			if r := view.RBAC; r != nil {
				if r.Total != 9 || r.Effective != 7 || r.Revoked != 2 || len(r.Recent) != 5 {
					t.Fatalf("wrong assignment counts or recent events: %+v", r)
				}
				for i, want := range []struct{ id, operation string }{
					{former, "role.revoked"}, {disabled, "role.revoked"}, {disabled, "account.disabled"},
					{former, "role.granted"}, {disabled, "role.granted"},
				} {
					e := r.Recent[i]
					wantParent := want.id == disabled && want.operation == "role.revoked"
					if e.Domain != audit.RBAC || e.TargetUserID == nil || *e.TargetUserID != want.id || e.Operation != want.operation || (e.UpstreamEventID != nil) != wantParent {
						t.Fatalf("unexpected recent role event at %d: %+v", i, e)
					}
				}
			}
			body, err := json.Marshal(view)
			check(t, err, nil)
			text := string(body)
			if !tc.membership && !strings.Contains(text, `"membership":null`) || !tc.rbac && !strings.Contains(text, `"rbac":null`) {
				t.Fatalf("inaccessible section not serialized as null: %s", body)
			}
			if !tc.membership && strings.Contains(text, "applicant-") || !tc.rbac && strings.Contains(text, "local test operator") {
				t.Fatal("overview exposed another domain's applicant name or operator")
			}
			for _, private := range []string{tc.token, "@example.invalid", `"email"`, `"sessions"`, `"credentials"`, `"authentication_method"`, `"permissions"`, `"status_history"`} {
				if strings.Contains(text, private) {
					t.Fatal("overview exposed private account, session or member detail")
				}
			}
		})
	}
}

func TestOverviewDoesNotDependOnAnUnreadableSection(t *testing.T) {
	f := setup(t)
	access, accessToken := f.user(t, "access", false)
	member, memberToken := f.user(t, "member", true)
	_, err := f.op("bootstrap", access, "", "")
	check(t, err, nil)
	_, err = f.service.Overview(f.ctx, memberToken)
	check(t, err, az.ErrForbidden)
	_, err = f.op("grant", member, "", az.MembershipAdmin)
	check(t, err, nil)
	before, err := f.service.Overview(f.ctx, memberToken)
	check(t, err, nil)
	if before.Membership == nil || before.Membership.Pending == nil || len(before.Membership.Pending) != 0 {
		t.Fatal("an empty pending queue must be an array")
	}

	// A global administrator must not see a partial result if an authorized section is unavailable.
	// 获准查看的模块不可用时，不能向全局管理员返回不完整的概览。
	_, err = f.db.Exec(f.ctx, `ALTER TABLE membership_departments RENAME TO offline_membership_departments`)
	check(t, err, nil)
	view, err := f.service.Overview(f.ctx, accessToken)
	check(t, err, az.ErrUnavailable)
	if view.Membership != nil || view.RBAC != nil {
		t.Fatal("unavailable membership returned a partial overview")
	}
	view, err = f.service.Overview(f.ctx, memberToken)
	check(t, err, az.ErrUnavailable)
	if view.Membership != nil || view.RBAC != nil {
		t.Fatal("failed read returned a partial overview")
	}
	_, err = f.db.Exec(f.ctx, `DELETE FROM role_permissions WHERE permission_id='membership.read'`)
	check(t, err, nil)
	view, err = f.service.Overview(f.ctx, accessToken)
	check(t, err, nil)
	if view.Membership != nil || view.RBAC == nil || view.RBAC.Effective != 4 {
		t.Fatalf("an inaccessible section changed the role overview: %+v", view)
	}
}
