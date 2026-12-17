//go:build integration

package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
)

func TestActivityCategoryUpdateContract(t *testing.T) {
	f := adminSetup(t)
	admin := f.activityAdmin(t)
	const path = "/api/v1/admin/activities"
	const fields = `"slug":"category-contract","title":"Category contract","format":"offline",
		"visibility":"public","eligibility":"authenticated","starts_at":"2026-02-01T00:00:00Z","ends_at":"2026-02-01T01:00:00Z"`
	f.request(t, admin, "", "POST", path, `{`+fields+`,"category":"workshop"}`, adminOrigin, 400)
	draft := `{` + fields + `,"categories":["workshop","other"]}`
	body := f.request(t, admin, "", "POST", path, draft, adminOrigin, 201)
	var detail activity.ActivityDetail
	if err := json.Unmarshal([]byte(body), &detail); err != nil || !slices.Equal(detail.Categories, []string{"workshop", "other"}) {
		t.Fatalf("created categories: %v, %v", detail.Categories, err)
	}
	target := path + "/" + detail.ID
	update := `{` + fields + `,"categories":["other","workshop"],"version":1}`
	route, _, err := f.routes.FindRoute(httptest.NewRequest("PUT", target, nil))
	if err != nil {
		t.Fatal(err)
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(update), &input); err != nil {
		t.Fatal(err)
	}
	schema := route.Operation.RequestBody.Value.Content["application/json"].Schema.Value
	if err := schema.VisitJSON(input); err != nil {
		t.Fatalf("versioned activity request rejected by OpenAPI: %v", err)
	}
	body = f.request(t, admin, "", "PUT", target, update, adminOrigin, 200)
	if err := json.Unmarshal([]byte(body), &detail); err != nil || !slices.Equal(detail.Categories, []string{"other", "workshop"}) {
		t.Fatalf("reordered categories: %v, %v", detail.Categories, err)
	}
}

func TestActivityCategoryHTTP(t *testing.T) {
	f := adminSetup(t)
	admin := f.activityAdmin(t)
	const public = "/api/v1/activity-categories"
	const manage = "/api/v1/admin/activity-categories"
	const names = `{"name_zh":"  读书会  ","name_en":" Book Club "}`
	f.request(t, nil, "", "POST", manage, names, adminOrigin, 401)
	f.request(t, f.manager, f.managerID, "POST", manage, names, adminOrigin, 403)
	f.request(t, admin, f.managerID, "POST", manage, names, adminOrigin, 401)
	f.request(t, admin, "", "POST", manage, names, "https://other.example", 403)
	f.request(t, admin, "", "POST", manage+"?code=other", names, adminOrigin, 400)
	f.request(t, admin, "", "POST", manage, `{"code":"other","name_zh":"读书会","name_en":"Book Club"}`, adminOrigin, 400)
	f.request(t, nil, "", "GET", public, names, "", 400)
	f.request(t, nil, "", "GET", public+"?code=other", "", "", 400)

	var created activity.ActivityCategoryPreset
	body := f.request(t, admin, "", "POST", manage, names, adminOrigin, 201)
	if err := json.Unmarshal([]byte(body), &created); err != nil || created.NameZH != "读书会" || created.NameEN != "Book Club" {
		t.Fatalf("created preset: %s, %v", body, err)
	}
	duplicate := f.request(t, admin, "", "POST", manage, `{"name_zh":"分享会","name_en":"book club"}`, adminOrigin, 409)
	if !strings.Contains(duplicate, `"activity_conflict"`) {
		t.Fatalf("duplicate name: %s", duplicate)
	}
	const rename = `{"name_zh":"实训","name_en":"Lab"}`
	f.request(t, admin, "", "PUT", manage+"/missing", rename, adminOrigin, 404)
	f.request(t, admin, "", "PUT", manage+"/workshop", `{"name_zh":"读书会","name_en":"Lab"}`, adminOrigin, 409)
	f.request(t, f.manager, f.managerID, "PUT", manage+"/workshop", rename, adminOrigin, 403)
	f.request(t, admin, f.managerID, "PUT", manage+"/workshop", rename, adminOrigin, 401)
	f.request(t, admin, "", "PUT", manage+"/workshop", rename, adminOrigin, 200)
	var list struct {
		Categories []activity.ActivityCategoryPreset `json:"categories"`
	}
	body = f.request(t, nil, "", "GET", public, "", "", 200)
	renamed := activity.ActivityCategoryPreset{Code: "workshop", ActivityCategoryInput: activity.ActivityCategoryInput{NameZH: "实训", NameEN: "Lab"}}
	if err := json.Unmarshal([]byte(body), &list); err != nil || !slices.Contains(list.Categories, renamed) || !slices.Contains(list.Categories, created) {
		t.Fatalf("public directory: %s, %v", body, err)
	}
	var page activity.AuditPage
	body = f.request(t, admin, "", "GET", "/api/v1/admin/activities/audit?operation=activity.category.updated", "", "", 200)
	if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Events) != 1 {
		t.Fatalf("category audit: %s, %v", body, err)
	}
	event := page.Events[0]
	if event.ActivityID != nil || event.TargetType != "category" || event.ActorID == nil || event.TargetID == nil || event.BeforeState == nil || *event.BeforeState == event.AfterState {
		t.Fatalf("invalid global category audit: %+v", event)
	}
}
