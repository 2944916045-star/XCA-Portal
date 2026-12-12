//go:build integration

package authorization_test

import (
	"slices"
	"strings"
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestAuditQueryFiltersAndKeysetAtTiedTimestamps(t *testing.T) {
	f := setup(t)
	actor, both, _ := f.memberAdmin(t, "audit-both")
	_, err := f.op("bootstrap", actor, "", "")
	check(t, err, nil)
	otherActor, member, _ := f.memberAdmin(t, "audit-member")
	target, _ := f.user(t, "audit-target", false)
	otherTarget, _ := f.user(t, "audit-other", false)
	const prefix = "00000000-0000-4000-8000-00000000000"
	const stamp = "2025-01-15T16:20:00.123456Z"
	_, err = f.db.Exec(f.ctx, `INSERT INTO audit_events(id,occurred_at,correlation_id,domain,operation,actor_id,actor_source,
		reason,target_type,target_user_id,before_state,after_state)
		SELECT ($1::text||n)::uuid, $2::text::timestamptz + delta * interval '1 microsecond', gen_random_uuid(),
			CASE n WHEN 3 THEN 'rbac' ELSE 'membership' END,
			CASE n WHEN 3 THEN 'account.disabled' WHEN 6 THEN 'membership.status_changed' ELSE 'membership.created' END,
			CASE n WHEN 4 THEN $3::uuid ELSE $4::uuid END, 'web', 'audit fixture',
			CASE n WHEN 3 THEN 'account' ELSE 'membership' END, CASE n WHEN 5 THEN $5::uuid ELSE $6::uuid END,
			CASE n WHEN 3 THEN 'active' WHEN 6 THEN 'pending' END,
			CASE n WHEN 3 THEN 'disabled' WHEN 6 THEN 'active' ELSE 'pending' END
		FROM (VALUES (1,0),(2,0),(3,0),(4,1),(5,1),(6,-1)) v(n,delta)`,
		prefix, stamp, otherActor, actor, otherTarget, target)
	check(t, err, nil)
	assertPage := func(token string, query az.AuditFilter, want ...string) az.AuditPage {
		t.Helper()
		page := f.auditPage(t, token, query)
		var ids []string
		for _, e := range page.Events {
			ids = append(ids, strings.TrimPrefix(e.ID, prefix))
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("filter %+v: got %v, want %v", query, ids, want)
		}
		return page
	}
	assertPage(both, az.AuditFilter{TargetUserID: target, Limit: 10}, "4", "3", "2", "1", "6")
	assertPage(both, az.AuditFilter{TargetUserID: target, From: stamp, To: stamp, Limit: 10}, "3", "2", "1")
	assertPage(both, az.AuditFilter{TargetUserID: target, From: "2025-01-16T00:20:00.123456001+08:00", Limit: 10}, "4")
	assertPage(both, az.AuditFilter{TargetUserID: target, To: "2025-01-15T16:20:00.123455999Z", Limit: 10}, "6")
	assertPage(both, az.AuditFilter{TargetUserID: target, Operation: "membership.created", Limit: 10}, "4", "2", "1")
	assertPage(both, az.AuditFilter{TargetUserID: target, ActorID: otherActor, Limit: 10}, "4")
	assertPage(both, az.AuditFilter{TargetUserID: target, TargetType: "account", Limit: 10}, "3")
	assertPage(both, az.AuditFilter{TargetUserID: target, Domain: "rbac", TargetType: "membership", Limit: 10})

	query := az.AuditFilter{TargetUserID: target, Limit: 2}
	first := assertPage(both, query, "4", "3")
	if first.NextCursor == nil || *first.NextCursor == first.Events[1].ID {
		t.Fatalf("missing opaque cursor: %+v", first)
	}
	query.Cursor = *first.NextCursor
	// A cursor from another visibility scope is a sort boundary, not permission to inspect its event.
	// 其他可见域产生的游标只是排序边界，不授予查看其事件的权限。
	second := assertPage(member, query, "2", "1")
	if second.NextCursor == nil {
		t.Fatal("missing continuation across tied timestamps")
	}
	query.Cursor = *second.NextCursor
	if last := assertPage(member, query, "6"); last.NextCursor != nil {
		t.Fatalf("unexpected continuation on last page: %+v", last)
	}

	// The same cursor must also work where its event never existed.
	// 同一游标在原事件从未存在的数据库中也应作为排序边界使用。
	other := setup(t)
	_, reader, _ := other.memberAdmin(t, "audit-reader")
	query.Cursor = *first.NextCursor
	if page := other.auditPage(t, reader, query); len(page.Events) != 0 || page.NextCursor != nil {
		t.Fatalf("unexpected page past absent boundary: %+v", page)
	}
}

func TestAuditQueryRejectsMalformedFilters(t *testing.T) {
	f := setup(t)
	_, token, _ := f.memberAdmin(t, "audit-validation")
	const start = "2025-01-01T00:00:00Z"
	for _, filter := range []az.AuditFilter{
		{Limit: 0}, {Limit: -1}, {Limit: 51}, {Limit: 1, Domain: "private"},
		{Limit: 1, Operation: "role.unknown"}, {Limit: 1, TargetType: "user"},
		{Limit: 1, ActorID: "invalid"}, {Limit: 1, TargetUserID: "invalid"}, {Limit: 1, CorrelationID: "invalid"},
		{Limit: 1, EventID: "invalid"}, {Limit: 1, Cursor: "00000000-0000-0000-0000-000000000001"},
		{Limit: 1, From: "2025-02-30T00:00:00Z"}, {Limit: 1, To: "2025-01-01"}, {Limit: 1, To: "2025-01-01T00:00:00+24:01"},
		{Limit: 1, From: start, To: "2024-12-31T23:59:59.999999999Z"}, {Limit: 1, From: start, To: "2025-04-01T00:00:00.000000001Z"},
	} {
		_, err := f.service.Audit(f.ctx, token, filter)
		check(t, err, az.ErrInvalid)
	}
	_ = f.auditPage(t, token, az.AuditFilter{Limit: 1, From: start, To: "2025-04-01T00:00:00Z"})
	_, err := f.service.AuditEvent(f.ctx, token, "not-an-event-id")
	check(t, err, az.ErrInvalid)
}
