//go:build integration

package authorization_test

import (
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestAssignmentEffectivenessIsSeparateFromRevocation(t *testing.T) {
	f, _ := setupLegacyRBAC(t)
	reader, token := f.user(t, "directory-reader", false)
	target, targetToken := f.user(t, "role-holder", false)
	_, err := f.op("bootstrap", reader, "", "")
	check(t, err, nil)
	accessID := f.legacyAccess(t, target)
	// Keep a grant fact without an eligible member, as can happen outside the controlled write paths.
	// 保留受控写入路径之外可能出现的分配记录，此时目标尚无有效成员资格。
	var memberID string
	check(t, f.db.QueryRow(f.ctx, `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
		VALUES ($1,'membership_admin','global','cli','fixture','existing grant') RETURNING id::text`, target).Scan(&memberID), nil)
	filter := az.Filter{UserID: target, ActiveOnly: true, Limit: 10}
	assertOpen := func(wantAccess, wantMember bool) {
		t.Helper()
		page, err := f.service.Assignments(f.ctx, token, filter)
		check(t, err, nil)
		if len(page.Assignments) != 2 {
			t.Fatalf("active_only omitted unrevoked facts: %+v", page)
		}
		want := map[string]bool{accessID: wantAccess, memberID: wantMember}
		for _, a := range page.Assignments {
			effective, found := want[a.ID]
			if !found || a.Effective != effective || a.RevokedAt != nil || a.RevokeSource != nil {
				t.Fatalf("expected unrevoked assignment with effective=%v, got %+v", effective, a)
			}
			delete(want, a.ID)
		}
	}
	assertOpen(false, false)
	webRevoke := az.Intent{Purpose: "rbac_revoke", AssignmentID: memberID}
	check(t, f.service.CheckIntent(f.ctx, token, webRevoke), az.ErrConflict)
	members := account.New(f.db)
	check(t, members.SetMembershipStatus(f.ctx, target, "pending"), nil)
	assertOpen(false, false)
	state, err := f.service.MyPermissions(f.ctx, targetToken)
	check(t, err, nil)
	if len(state.Roles) != 0 || len(state.Permissions) != 0 {
		t.Fatalf("authorization disagrees with the pending member's assignment results: %+v", state)
	}
	check(t, members.SetMembershipStatus(f.ctx, target, "active"), nil)
	assertOpen(false, true)
	state, err = f.service.MyPermissions(f.ctx, targetToken)
	check(t, err, nil)
	if len(state.Roles) != 1 || !slices.Contains(state.Permissions, az.MembershipManage) || slices.Contains(state.Permissions, az.AssignmentRead) {
		t.Fatalf("incomplete legacy grant enabled role management: %+v", state)
	}
	_, err = f.service.Catalog(f.ctx, targetToken)
	check(t, err, az.ErrForbidden)
	_, err = f.op("grant", target, "", az.ActivityAdmin)
	check(t, err, az.ErrConflict)
	_, err = f.bundle(target, "operations_admin")
	check(t, err, az.ErrConflict)
	_, err = f.bundle(target, "full_admin")
	check(t, err, az.ErrConflict)
	assertOpen(false, true)
	check(t, f.service.CheckIntent(f.ctx, token, webRevoke), nil)
	_, err = f.db.Exec(f.ctx, `UPDATE users SET status='disabled' WHERE id=$1`, target)
	check(t, err, nil)
	assertOpen(false, false)
	check(t, f.service.CheckIntent(f.ctx, token, webRevoke), az.ErrConflict)
	_, err = f.service.MyPermissions(f.ctx, targetToken)
	check(t, err, az.ErrUnauthenticated)

	ended, err := f.op("revoke", "", memberID, "")
	check(t, err, nil)
	if ended.ID != memberID || ended.Effective || ended.RevokedAt == nil || ended.GrantReason != "existing grant" {
		t.Fatalf("CLI revocation lost grant or revocation facts: %+v", ended)
	}
	filter.Role = az.MembershipAdmin
	page, err := f.service.Assignments(f.ctx, token, filter)
	check(t, err, nil)
	if len(page.Assignments) != 0 {
		t.Fatalf("active_only included a revoked assignment: %+v", page)
	}
	filter.ActiveOnly = false
	page, err = f.service.Assignments(f.ctx, token, filter)
	check(t, err, nil)
	if len(page.Assignments) != 1 || page.Assignments[0].ID != ended.ID || page.Assignments[0].Effective || page.Assignments[0].RevokedAt == nil {
		t.Fatalf("history omitted or misrepresented the revoked assignment: %+v", page)
	}
}
