//go:build integration

package authorization_test

import (
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func (f fixture) auditPage(t *testing.T, token string, filter az.AuditFilter) az.AuditPage {
	t.Helper()
	page, err := f.service.Audit(f.ctx, token, filter)
	check(t, err, nil)
	if page.Events == nil {
		t.Fatal("expected events array")
	}
	return page
}

func TestAuditQueryDomainIsolationAndVisibleParents(t *testing.T) {
	f := setup(t)
	access, accessToken := f.user(t, "audit-access", false)
	_, err := f.op("bootstrap", access, "", "")
	check(t, err, nil)
	_, memberToken, _ := f.memberAdmin(t, "audit-manager")
	both, bothToken, _ := f.memberAdmin(t, "audit-both")
	_, err = f.bundle(both, "full_admin")
	check(t, err, nil)
	target, revokedToken, role := f.memberAdmin(t, "audit-target")
	members := account.New(f.db)
	check(t, members.SetDepartmentAssignment(f.ctx, target, "ai", true), nil)
	check(t, members.SetMembershipStatus(f.ctx, target, "left"), nil)
	history, err := f.service.Assignments(f.ctx, accessToken, az.Filter{UserID: target, Limit: 10})
	check(t, err, nil)
	if len(history.Assignments) != 1 || history.Assignments[0].RevokeReason != nil {
		t.Fatal("assignment directory exposed a membership decision")
	}

	var parent, department, revoked audit.Event
	all := f.auditPage(t, bothToken, az.AuditFilter{TargetUserID: target, Limit: 50})
	for _, event := range all.Events {
		switch {
		case event.Operation == "membership.status_changed" && event.AfterState == "left":
			parent = event
		case event.Operation == "department.ended":
			department = event
		case event.Operation == "role.revoked":
			revoked = event
		}
	}
	if parent.ID == "" || department.DepartmentSlug == nil || *department.DepartmentSlug != "ai" ||
		revoked.RoleAssignmentID == nil || *revoked.RoleAssignmentID != role.ID {
		t.Fatalf("missing exit events: %+v", all)
	}
	for _, row := range []struct {
		token   string
		domains []audit.Domain
		exact   []string
		group   []string
	}{
		{memberToken, []audit.Domain{audit.Membership}, []string{parent.ID}, []string{parent.ID, department.ID}},
		{accessToken, []audit.Domain{audit.Membership, audit.RBAC}, []string{parent.ID}, []string{parent.ID, department.ID, revoked.ID}},
		{bothToken, []audit.Domain{audit.Membership, audit.RBAC}, []string{parent.ID}, []string{parent.ID, department.ID, revoked.ID}},
	} {
		page := f.auditPage(t, row.token, az.AuditFilter{TargetUserID: target, Limit: 50})
		for _, event := range page.Events {
			if !slices.Contains(row.domains, event.Domain) || event.TargetUserID == nil || *event.TargetUserID != target {
				t.Fatalf("unexpected event in %v: %+v", row.domains, event)
			}
		}
		for _, query := range []struct {
			filter az.AuditFilter
			want   []string
		}{
			{az.AuditFilter{EventID: parent.ID, Limit: 50}, row.exact},
			{az.AuditFilter{CorrelationID: parent.CorrelationID, Limit: 50}, row.group},
		} {
			found := f.auditPage(t, row.token, query.filter)
			if len(found.Events) != len(query.want) || found.NextCursor != nil {
				t.Fatalf("filter %+v in %v returned %+v", query.filter, row.domains, found)
			}
			for _, event := range found.Events {
				if !slices.Contains(query.want, event.ID) {
					t.Fatalf("unexpected related event %+v", event)
				}
				detail, err := f.service.AuditEvent(f.ctx, row.token, event.ID)
				check(t, err, nil)
				for _, item := range []audit.Event{event, detail} {
					wantParent := event.ID != parent.ID && slices.Contains(row.domains, audit.Membership)
					if item.ID == revoked.ID && !wantParent && item.Reason != nil {
						t.Fatal("role event leaked the upstream membership decision")
					}
					if item.ID != event.ID || (item.UpstreamEventID != nil) != wantParent || wantParent && *item.UpstreamEventID != parent.ID {
						t.Fatalf("wrong upstream projection for %v: %+v", row.domains, item)
					}
				}
			}
		}
	}
	for _, row := range []struct{ token, hiddenDomain, hiddenID string }{
		{memberToken, "rbac", revoked.ID},
	} {
		page := f.auditPage(t, row.token, az.AuditFilter{Domain: row.hiddenDomain, Limit: 1})
		if len(page.Events) != 0 || page.NextCursor != nil {
			t.Fatalf("hidden domain returned %+v", page)
		}
		for _, id := range []string{row.hiddenID, "00000000-0000-0000-0000-000000000001"} {
			_, err := f.service.AuditEvent(f.ctx, row.token, id)
			check(t, err, az.ErrAuditNotFound)
		}
	}
	// A missing catalog permission must still redact cross-domain linkage, even for a global administrator.
	// 即使是全局管理员，目录权限缺失时仍须隐藏跨域关联。
	_, err = f.db.Exec(f.ctx, `DELETE FROM role_permissions WHERE permission_id='audit.membership.read'`)
	check(t, err, nil)
	hidden := f.auditPage(t, accessToken, az.AuditFilter{CorrelationID: parent.CorrelationID, Limit: 50})
	if len(hidden.Events) != 1 || hidden.Events[0].ID != revoked.ID || hidden.Events[0].Reason != nil || hidden.Events[0].UpstreamEventID != nil {
		t.Fatalf("inaccessible membership decision leaked: %+v", hidden)
	}
	_, err = f.service.AuditEvent(f.ctx, accessToken, parent.ID)
	check(t, err, az.ErrAuditNotFound)
	_, err = f.service.Audit(f.ctx, revokedToken, az.AuditFilter{Limit: 1})
	check(t, err, az.ErrForbidden)
	_, err = f.service.AuditEvent(f.ctx, revokedToken, parent.ID)
	check(t, err, az.ErrForbidden)
}
