//go:build integration

package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/rbachttp"
)

func TestAdminHTTPScopesProtectStatisticsFiltersAndDetails(t *testing.T) {
	f := adminSetup(t)
	audit, overview := rbachttp.AuditPath, rbachttp.OverviewPath
	f.request(t, nil, "", "GET", audit, "", "", 401)
	f.request(t, f.ordinary, f.ordinaryID, "GET", audit, "", "", 403)
	f.request(t, f.ordinary, f.ordinaryID, "GET", overview, "", "", 403)
	var membership, role string
	ctx := t.Context()
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM audit_events WHERE operation='membership.created'`).Scan(&membership); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM audit_events WHERE operation='role.granted'`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		cookie                              *http.Cookie
		actor, visible, hidden, otherDomain string
	}{{f.manager, f.managerID, membership, role, "rbac"}, {f.access, f.accessID, role, membership, "membership"}} {
		get := func(path string, want int) string {
			return f.request(t, test.cookie, test.actor, "GET", path, "", "", want)
		}
		summary := get(overview, 200)
		if !strings.Contains(summary, `"`+test.otherDomain+`":null`) || strings.Contains(summary, test.hidden) || !strings.Contains(summary, test.visible) {
			t.Fatal("overview included unavailable data or omitted recent authorized events")
		}
		if unavailable, missing := get(audit+"/"+test.hidden, 404), get(audit+"/bc9f17de-3023-49bd-9306-1d1377848613", 404); unavailable != missing {
			t.Fatal("detail differentiates unavailable events from nonexistent events")
		}
		get(audit+"/"+test.visible, 200)
		for _, filter := range []string{"domain=" + test.otherDomain, "event_id=" + test.hidden} {
			body := get(audit+"?"+filter, 200)
			var page struct {
				Events []json.RawMessage `json:"events"`
				Cursor *string           `json:"next_cursor"`
			}
			if err := json.Unmarshal([]byte(body), &page); err != nil || page.Events == nil || len(page.Events) != 0 || page.Cursor != nil {
				t.Fatalf("filtered invisible event: %s", body)
			}
		}
	}
	if _, err := az.New(f.pool).Operate(ctx, az.Operation{Action: "grant", UserID: f.managerID, Role: az.AccessAdmin, Operator: "test", Reason: "combined duties"}); err != nil {
		t.Fatal(err)
	}
	body := f.request(t, f.manager, f.managerID, "GET", overview, "", "", 200)
	if !strings.Contains(body, membership) || !strings.Contains(body, role) {
		t.Fatal("combined overview omitted an authorized domain")
	}
	f.request(t, f.manager, "", "GET", audit+"?limit=51", "", "", 400)
	f.request(t, f.manager, "", "GET", audit+"?other=true", "", "", 400)
	f.request(t, f.manager, "", "GET", overview+"?domain=rbac", "", "", 400)
	f.request(t, f.manager, "", "GET", audit, `{}`, "", 400)
}

func TestAuditHTTPFiltersByOperatorAndAssignmentWithinVisibleDomains(t *testing.T) {
	f := adminSetup(t)
	ctx := t.Context()
	const path = rbachttp.AuditPath + "?"
	operator := strings.Repeat("𠮷", 120)
	operatorQuery := "operator=" + url.QueryEscape(operator)
	f.request(t, f.ordinary, "", "GET", path+operatorQuery, "", "", 403)
	role, err := az.New(f.pool).Operate(ctx, az.Operation{
		Action: "grant", UserID: f.ordinaryID, Role: az.AccessAdmin, Operator: operator, Reason: "audit filter fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	var departmentID, departmentEvent, roleEvent string
	if err := f.pool.QueryRow(ctx, `INSERT INTO membership_departments (user_id,department_slug)
		VALUES ($1,'ai') RETURNING id::text`, f.managerID).Scan(&departmentID); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM audit_events WHERE department_assignment_id=$1::text::bigint`, departmentID).Scan(&departmentEvent); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM audit_events WHERE role_assignment_id=$1`, role.ID).Scan(&roleEvent); err != nil {
		t.Fatal(err)
	}
	roleQuery := "role_assignment_id=" + role.ID
	deptQuery := "department_assignment_id=" + departmentID
	for _, test := range []struct {
		reader      *http.Cookie
		query, want string
	}{
		{f.access, operatorQuery, roleEvent}, {f.manager, operatorQuery, ""},
		{f.access, roleQuery, roleEvent}, {f.manager, roleQuery, ""},
		{f.manager, deptQuery, departmentEvent}, {f.access, deptQuery, ""},
		{f.access, operatorQuery + "&" + roleQuery, roleEvent}, {f.access, "operator=test&" + roleQuery, ""},
		{f.access, "operator=+test", ""}, {f.access, "operator=%25", ""},
		{f.manager, "department_assignment_id=9223372036854775807", ""},
	} {
		body := f.request(t, test.reader, "", "GET", path+test.query, "", "", 200)
		var page az.AuditPage
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatal(err)
		}
		if page.Events == nil || page.NextCursor != nil ||
			test.want == "" && len(page.Events) != 0 ||
			test.want != "" && (len(page.Events) != 1 || page.Events[0].ID != test.want) {
			t.Fatalf("filter %s: got %s, want event %q", test.query, body, test.want)
		}
	}
}

func TestAuditHTTPRejectsInvalidOrPrivateFilterValues(t *testing.T) {
	f := adminSetup(t)
	const path = rbachttp.AuditPath + "?"
	for _, query := range []string{
		"operator=", "operator=%E3%80%80", "operator=%FF", "operator=x%C2%85", "operator=" + url.QueryEscape(strings.Repeat("𠮷", 121)),
		"role_assignment_id=invalid", "department_assignment_id=0", "department_assignment_id=01",
		"department_assignment_id=-1", "department_assignment_id=%2B1", "department_assignment_id=1.5",
		"department_assignment_id=9223372036854775808",
		"invitation_id=invalid", "actor_source=other", "operator=admin%40example.invalid",
	} {
		f.request(t, f.manager, "", "GET", path+query, "", "", 400)
	}
}
